package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"
)

type addedToken struct {
	ID         int64  `json:"id"`
	Content    string `json:"content"`
	SingleWord bool   `json:"single_word"`
	LStrip     bool   `json:"lstrip"`
	RStrip     bool   `json:"rstrip"`
	Normalized bool   `json:"normalized"`
	Special    bool   `json:"special"`
}

type trieNode struct {
	children map[byte]*trieNode
	tok      *addedToken
}

// BPETokenizer is a pure-Go implementation matching mmBERT-base / HuggingFace tokenizer.json:
//   - leftmost-longest added_tokens splitting (with lstrip/rstrip support)
//   - normalizer: Replace(" " -> "▁")
//   - pre_tokenizer: Metaspace(replacement="▁", prepend_scheme="always", split=true)
//   - model: BPE with ignore_merges, fuse_unk, byte_fallback
type BPETokenizer struct {
	vocab        map[string]int64
	mergeRanks   map[string]int
	specialToks  map[string]int64
	addedTrie    *trieNode
	byteTokIDs   [256]int64
	byteTokStrs  [256]string
	hasByteTok   [256]bool
	unkID        int64
	unkToken     string
	padID        int64
	bosID        int64
	eosID        int64
	maskID       int64
	maskToken    string
	replacement  string
	prependFirst bool
	ignoreMerges bool
	fuseUnk      bool
	byteFallback bool
}

type rawTokenizerJSON struct {
	AddedTokens []addedToken `json:"added_tokens"`
	Model       struct {
		Type         string           `json:"type"`
		UnkToken     string           `json:"unk_token"`
		FuseUnk      bool             `json:"fuse_unk"`
		ByteFallback bool             `json:"byte_fallback"`
		IgnoreMerges bool             `json:"ignore_merges"`
		Vocab        map[string]int64 `json:"vocab"`
		Merges       json.RawMessage  `json:"merges"`
	} `json:"model"`
	PreTokenizer struct {
		Type          string `json:"type"`
		Replacement   string `json:"replacement"`
		PrependScheme string `json:"prepend_scheme"`
		Split         bool   `json:"split"`
	} `json:"pre_tokenizer"`
}

func (n *trieNode) insert(s string, tok *addedToken) {
	cur := n
	for i := 0; i < len(s); i++ {
		b := s[i]
		if cur.children == nil {
			cur.children = make(map[byte]*trieNode)
		}
		nxt, ok := cur.children[b]
		if !ok {
			nxt = &trieNode{}
			cur.children[b] = nxt
		}
		cur = nxt
	}
	cur.tok = tok
}

func (n *trieNode) matchLongest(s string, pos int) *addedToken {
	cur := n
	var best *addedToken
	for i := pos; i < len(s); i++ {
		if cur.children == nil {
			break
		}
		nxt, ok := cur.children[s[i]]
		if !ok {
			break
		}
		cur = nxt
		if cur.tok != nil {
			best = cur.tok
		}
	}
	return best
}

func isWordByte(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func LoadBPETokenizer(path string) (*BPETokenizer, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read tokenizer.json: %w", err)
	}
	var raw rawTokenizerJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse tokenizer.json: %w", err)
	}
	if raw.Model.Type != "BPE" {
		return nil, fmt.Errorf("unsupported tokenizer model type: %q (expected BPE)", raw.Model.Type)
	}

	tok := &BPETokenizer{
		vocab:        raw.Model.Vocab,
		specialToks:  make(map[string]int64),
		addedTrie:    &trieNode{},
		replacement:  raw.PreTokenizer.Replacement,
		maskToken:    "<mask>",
		unkToken:     "<unk>",
		padID:        0,
		eosID:        1,
		bosID:        2,
		unkID:        3,
		maskID:       4,
		ignoreMerges: raw.Model.IgnoreMerges,
		fuseUnk:      raw.Model.FuseUnk,
		byteFallback: raw.Model.ByteFallback,
	}
	if tok.replacement == "" {
		tok.replacement = "▁"
	}
	tok.prependFirst = (raw.PreTokenizer.PrependScheme == "" || raw.PreTokenizer.PrependScheme == "always" || raw.PreTokenizer.PrependScheme == "first")

	addedList := make([]addedToken, len(raw.AddedTokens))
	copy(addedList, raw.AddedTokens)
	for i := range addedList {
		at := &addedList[i]
		if at.Content != "" {
			tok.addedTrie.insert(at.Content, at)
		}
		if _, ok := tok.vocab[at.Content]; !ok {
			tok.vocab[at.Content] = at.ID
		}
		if at.Special {
			tok.specialToks[at.Content] = at.ID
		}
		switch at.Content {
		case "<pad>":
			tok.padID = at.ID
		case "<eos>":
			tok.eosID = at.ID
		case "<bos>":
			tok.bosID = at.ID
		case "<unk>":
			tok.unkID = at.ID
			tok.unkToken = at.Content
		case "<mask>":
			tok.maskID = at.ID
			tok.maskToken = at.Content
		}
	}
	if raw.Model.UnkToken != "" {
		tok.unkToken = raw.Model.UnkToken
		if id, ok := tok.vocab[raw.Model.UnkToken]; ok {
			tok.unkID = id
		}
	}

	// Precompute byte_fallback tokens like "<0x0A>"
	for b := 0; b < 256; b++ {
		key := fmt.Sprintf("<0x%02X>", b)
		if id, ok := tok.vocab[key]; ok {
			tok.byteTokIDs[b] = id
			tok.byteTokStrs[b] = key
			tok.hasByteTok[b] = true
		}
	}

	// Parse merges (supports both ["a b", ...] and [["a","b"], ...] formats)
	var strMerges []string
	if err := json.Unmarshal(raw.Model.Merges, &strMerges); err == nil {
		tok.mergeRanks = make(map[string]int, len(strMerges))
		for i, m := range strMerges {
			sp := strings.IndexByte(m, ' ')
			if sp > 0 && sp+1 < len(m) {
				tok.mergeRanks[m[:sp]+"\x00"+m[sp+1:]] = i
			}
		}
	} else {
		var pairMerges [][]string
		if err2 := json.Unmarshal(raw.Model.Merges, &pairMerges); err2 != nil {
			return nil, fmt.Errorf("parse merges: %w / %w", err, err2)
		}
		tok.mergeRanks = make(map[string]int, len(pairMerges))
		for i, pair := range pairMerges {
			if len(pair) == 2 {
				tok.mergeRanks[pair[0]+"\x00"+pair[1]] = i
			}
		}
	}

	return tok, nil
}

// Encode converts text into token IDs without adding special BOS/EOS tokens.
// Matches HuggingFace tokenizers' AddedVocabulary splitting (leftmost-longest, lstrip/rstrip)
// followed by Replace(" "->"▁") + Metaspace(prepend_scheme="always", split=true) + BPE.
func (t *BPETokenizer) Encode(text string) []int64 {
	if text == "" {
		return nil
	}

	var out []int64
	segStart := 0
	prevRStrip := false
	pos := 0
	for pos < len(text) {
		at := t.addedTrie.matchLongest(text, pos)
		if at != nil && at.SingleWord {
			// Ensure word boundaries if single_word is requested
			if pos > 0 {
				pr, _ := utf8.DecodeLastRuneInString(text[:pos])
				if isWordByte(pr) {
					at = nil
				}
			}
			end := pos
			if at != nil {
				end = pos + len(at.Content)
				if end < len(text) {
					nr, _ := utf8.DecodeRuneInString(text[end:])
					if isWordByte(nr) {
						at = nil
					}
				}
			}
		}
		if at != nil {
			seg := text[segStart:pos]
			if prevRStrip {
				seg = strings.TrimLeftFunc(seg, unicode.IsSpace)
			}
			if at.LStrip {
				seg = strings.TrimRightFunc(seg, unicode.IsSpace)
			}
			if seg != "" {
				out = append(out, t.encodePlainSegment(seg)...)
			}
			out = append(out, at.ID)
			pos += len(at.Content)
			segStart = pos
			prevRStrip = at.RStrip
			continue
		}
		_, size := utf8.DecodeRuneInString(text[pos:])
		if size <= 0 {
			size = 1
		}
		pos += size
	}

	if segStart < len(text) {
		seg := text[segStart:]
		if prevRStrip {
			seg = strings.TrimLeftFunc(seg, unicode.IsSpace)
		}
		if seg != "" {
			out = append(out, t.encodePlainSegment(seg)...)
		}
	}

	if t.fuseUnk && len(out) > 1 {
		fused := out[:0]
		prevUnk := false
		for _, id := range out {
			if id == t.unkID {
				if prevUnk {
					continue
				}
				prevUnk = true
			} else {
				prevUnk = false
			}
			fused = append(fused, id)
		}
		out = fused
	}
	return out
}

func (t *BPETokenizer) encodePlainSegment(seg string) []int64 {
	// Normalizer: Replace(" " -> "▁")
	norm := strings.ReplaceAll(seg, " ", t.replacement)
	// PreTokenizer: Metaspace(replacement="▁", prepend_scheme="always", split=true)
	if t.prependFirst && !strings.HasPrefix(norm, t.replacement) {
		norm = t.replacement + norm
	}

	// Split before every occurrence of replacement, keeping the leading "▁" on each piece.
	// Note: consecutive "▁▁" splits into ["▁", "▁"], matching tokenizers Metaspace split=true.
	var out []int64
	start := 0
	repLen := len(t.replacement)
	for i := repLen; i <= len(norm)-repLen; {
		if strings.HasPrefix(norm[i:], t.replacement) {
			if i > start {
				out = append(out, t.bpePiece(norm[start:i])...)
			}
			start = i
			i += repLen
		} else {
			_, size := utf8.DecodeRuneInString(norm[i:])
			if size <= 0 {
				size = 1
			}
			i += size
		}
	}
	if start < len(norm) {
		out = append(out, t.bpePiece(norm[start:])...)
	}
	return out
}

func (t *BPETokenizer) bpePiece(piece string) []int64 {
	if piece == "" {
		return nil
	}
	// Only shortcut direct vocab lookup when ignore_merges=true or single rune
	if t.ignoreMerges || utf8.RuneCountInString(piece) <= 1 {
		if id, ok := t.vocab[piece]; ok {
			return []int64{id}
		}
	}

	// Build initial symbol sequence per UTF-8 rune:
	// rune string if in vocab, else byte_fallback "<0xXX>" tokens if all bytes mapped, else unkToken.
	syms := make([]string, 0, len(piece))
	for _, r := range piece {
		rs := string(r)
		if _, ok := t.vocab[rs]; ok {
			syms = append(syms, rs)
			continue
		}
		if t.byteFallback {
			allMapped := true
			for i := 0; i < len(rs); i++ {
				if !t.hasByteTok[rs[i]] {
					allMapped = false
					break
				}
			}
			if allMapped {
				for i := 0; i < len(rs); i++ {
					syms = append(syms, t.byteTokStrs[rs[i]])
				}
				continue
			}
		}
		syms = append(syms, t.unkToken)
	}

	// Iteratively merge the lowest-rank adjacent pair
	for len(syms) > 1 {
		bestRank := -1
		bestIdx := -1
		for i := 0; i < len(syms)-1; i++ {
			rank, ok := t.mergeRanks[syms[i]+"\x00"+syms[i+1]]
			if ok && (bestRank == -1 || rank < bestRank) {
				bestRank = rank
				bestIdx = i
			}
		}
		if bestIdx < 0 {
			break
		}
		syms[bestIdx] = syms[bestIdx] + syms[bestIdx+1]
		copy(syms[bestIdx+1:], syms[bestIdx+2:])
		syms = syms[:len(syms)-1]
	}

	out := make([]int64, 0, len(syms))
	for _, s := range syms {
		if id, ok := t.vocab[s]; ok {
			out = append(out, id)
			continue
		}
		if t.byteFallback && len(s) > 0 {
			allMapped := true
			for i := 0; i < len(s); i++ {
				if !t.hasByteTok[s[i]] {
					allMapped = false
					break
				}
			}
			if allMapped {
				for i := 0; i < len(s); i++ {
					out = append(out, t.byteTokIDs[s[i]])
				}
				continue
			}
		}
		out = append(out, t.unkID)
	}
	return out
}
