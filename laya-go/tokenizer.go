package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// BPETokenizer is a pure-Go implementation matching mmBERT-base / HuggingFace tokenizer.json:
//   normalizer: Replace(" " -> "▁")
//   pre_tokenizer: Metaspace(replacement="▁", prepend_scheme="always", split=true)
//   model: BPE with byte_fallback=true
type BPETokenizer struct {
	vocab        map[string]int64
	mergeRanks   map[string]int
	specialToks  map[string]int64
	byteTokIDs   [256]int64
	hasByteTok   [256]bool
	unkID        int64
	padID        int64
	bosID        int64
	eosID        int64
	maskID       int64
	maskToken    string
	replacement  string
	prependFirst bool
}

type rawTokenizerJSON struct {
	AddedTokens []struct {
		ID      int64  `json:"id"`
		Content string `json:"content"`
		Special bool   `json:"special"`
	} `json:"added_tokens"`
	Model struct {
		Type         string           `json:"type"`
		UnkToken     string           `json:"unk_token"`
		ByteFallback bool             `json:"byte_fallback"`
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
		vocab:       raw.Model.Vocab,
		specialToks: make(map[string]int64),
		replacement: raw.PreTokenizer.Replacement,
		maskToken:   "<mask>",
		padID:       0,
		eosID:       1,
		bosID:       2,
		unkID:       3,
		maskID:      4,
	}
	if tok.replacement == "" {
		tok.replacement = "▁"
	}
	tok.prependFirst = (raw.PreTokenizer.PrependScheme == "" || raw.PreTokenizer.PrependScheme == "always" || raw.PreTokenizer.PrependScheme == "first")

	for _, at := range raw.AddedTokens {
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
		case "<mask>":
			tok.maskID = at.ID
			tok.maskToken = at.Content
		}
	}
	if raw.Model.UnkToken != "" {
		if id, ok := tok.vocab[raw.Model.UnkToken]; ok {
			tok.unkID = id
		}
	}

	// Precompute byte_fallback tokens like "<0x0A>"
	for b := 0; b < 256; b++ {
		key := fmt.Sprintf("<0x%02X>", b)
		if id, ok := tok.vocab[key]; ok {
			tok.byteTokIDs[b] = id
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
func (t *BPETokenizer) Encode(text string) []int64 {
	if text == "" {
		return nil
	}
	// Replace ASCII space with Metaspace replacement rune ("▁")
	norm := strings.ReplaceAll(text, " ", t.replacement)
	if t.prependFirst && !strings.HasPrefix(norm, t.replacement) {
		norm = t.replacement + norm
	}

	// Split on Metaspace boundaries keeping the leading "▁" on each piece (split=true)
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
			i++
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
	if id, ok := t.vocab[piece]; ok {
		return []int64{id}
	}

	// Initial symbols: each UTF-8 rune as a string (falling back to byte tokens later if unknown)
	runes := []rune(piece)
	syms := make([]string, len(runes))
	for i, r := range runes {
		syms[i] = string(r)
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
		// Byte fallback for unknown subword
		allMapped := true
		for i := 0; i < len(s); i++ {
			if !t.hasByteTok[s[i]] {
				allMapped = false
				break
			}
		}
		if allMapped && len(s) > 0 {
			for i := 0; i < len(s); i++ {
				out = append(out, t.byteTokIDs[s[i]])
			}
		} else {
			out = append(out, t.unkID)
		}
	}
	return out
}
