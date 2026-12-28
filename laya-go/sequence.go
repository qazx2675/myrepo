package main

import (
	"math"
	"strings"
)

const (
	QTypeChoice int64 = 0
	QTypeScore  int64 = 1
	QTypeNoul   int64 = 2
)

type EncodedSequence struct {
	InputIDs      []int64
	AttentionMask []int64
	MarkerPos     []int64
	MarkerMask    []uint8
	QType         int64
	NumOptions    int
}

// BuildChoiceSequence reproduces laya.common.build_sequence + render_options for qtype="choice":
//   option text: key if desc == "" else key + ": " + desc
//   sequence: [CLS] "choice question: <ins>" [SEP] [MASK] " <opt0>" [MASK] " <opt1>" ... [SEP] <state_ids> [SEP]
func BuildChoiceSequence(tok *BPETokenizer, state, instructions string, keys, descriptions []string, maxLen, headMaxLen int) EncodedSequence {
	if maxLen <= 0 {
		maxLen = 1024
	}
	if headMaxLen <= 0 {
		headMaxLen = 256
	}
	n := len(keys)
	if n == 0 {
		n = len(descriptions)
	}
	if n == 0 {
		return EncodedSequence{}
	}

	insClean := strings.ReplaceAll(instructions, tok.maskToken, " ")
	headIDs := tok.Encode("choice question: " + insClean)

	optIDs := make([][]int64, n)
	totalOptLen := 0
	for i := 0; i < n; i++ {
		var key, desc string
		if i < len(keys) {
			key = keys[i]
		}
		if i < len(descriptions) {
			desc = descriptions[i]
		}
		var rendered string
		if desc == "" {
			rendered = key
		} else if key == "" {
			rendered = desc
		} else {
			rendered = key + ": " + desc
		}
		clean := strings.ReplaceAll(rendered, tok.maskToken, " ")
		toks := tok.Encode(" " + clean)
		if len(toks) > 48 {
			toks = toks[:48]
		}
		o := make([]int64, 0, 1+len(toks))
		o = append(o, tok.maskID)
		o = append(o, toks...)
		optIDs[i] = o
		totalOptLen += len(o)
	}

	optBudget := headMaxLen - totalOptLen
	if optBudget < 16 {
		per := (headMaxLen - 16) / len(optIDs)
		if per < 4 {
			per = 4
		}
		totalOptLen = 0
		for i := range optIDs {
			if len(optIDs[i]) > per {
				optIDs[i] = optIDs[i][:per]
			}
			totalOptLen += len(optIDs[i])
		}
		optBudget = headMaxLen - totalOptLen
	}

	headLimit := optBudget
	if headLimit < 8 {
		headLimit = 8
	}
	if len(headIDs) > headLimit {
		headIDs = headIDs[:headLimit]
	}

	ids := make([]int64, 0, maxLen)
	ids = append(ids, tok.bosID)
	ids = append(ids, headIDs...)
	ids = append(ids, tok.eosID)

	markers := make([]int64, 0, len(optIDs))
	for _, o := range optIDs {
		markers = append(markers, int64(len(ids)))
		ids = append(ids, o...)
	}
	ids = append(ids, tok.eosID)

	room := maxLen - len(ids) - 1
	if room < 0 {
		room = 0
	}
	stateClean := strings.ReplaceAll(state, tok.maskToken, " ")
	stateIDs := tok.Encode(stateClean)
	if len(stateIDs) > room {
		stateIDs = stateIDs[:room]
	}
	ids = append(ids, stateIDs...)
	ids = append(ids, tok.eosID)

	if len(ids) > maxLen {
		ids = ids[:maxLen]
	}

	validMarkers := make([]int64, 0, len(markers))
	for _, m := range markers {
		if int(m) < len(ids) {
			validMarkers = append(validMarkers, m)
		}
	}

	// ONNX graph requires at least 2 marker columns (topk(2) baked into exported head)
	kCols := len(validMarkers)
	if kCols < 2 {
		kCols = 2
	}
	mpos := make([]int64, kCols)
	mmask := make([]uint8, kCols)
	for i, m := range validMarkers {
		mpos[i] = m
		mmask[i] = 1
	}

	att := make([]int64, len(ids))
	for i := range att {
		att[i] = 1
	}

	return EncodedSequence{
		InputIDs:      ids,
		AttentionMask: att,
		MarkerPos:     mpos,
		MarkerMask:    mmask,
		QType:         QTypeChoice,
		NumOptions:    len(validMarkers),
	}
}

func Softmax(logits []float32, k int, temperature float64) []float64 {
	if k <= 0 {
		return nil
	}
	if k > len(logits) {
		k = len(logits)
	}
	if temperature <= 0 {
		temperature = 1.0
	}
	maxV := float64(logits[0]) / temperature
	for i := 1; i < k; i++ {
		v := float64(logits[i]) / temperature
		if v > maxV {
			maxV = v
		}
	}
	probs := make([]float64, k)
	sum := 0.0
	for i := 0; i < k; i++ {
		e := math.Exp(float64(logits[i])/temperature - maxV)
		probs[i] = e
		sum += e
	}
	if sum == 0 {
		for i := range probs {
			probs[i] = 1.0 / float64(k)
		}
		return probs
	}
	for i := range probs {
		probs[i] /= sum
	}
	return probs
}

// EntropyConfidence reproduces laya.common.confidence_from_probs: 1 - H(p)/log(k).
func EntropyConfidence(probs []float64) float64 {
	k := len(probs)
	if k < 2 {
		return 1.0
	}
	ent := 0.0
	for _, p := range probs {
		cp := p
		if cp < 1e-12 {
			cp = 1e-12
		} else if cp > 1.0 {
			cp = 1.0
		}
		ent -= cp * math.Log(cp)
	}
	score := 1.0 - ent/math.Log(float64(k))
	if score < 0 {
		return 0
	}
	if score > 1 {
		return 1
	}
	return score
}

func TopProb(probs []float64) (int, float64) {
	if len(probs) == 0 {
		return -1, 0
	}
	bestIdx := 0
	bestP := probs[0]
	for i := 1; i < len(probs); i++ {
		if probs[i] > bestP {
			bestP = probs[i]
			bestIdx = i
		}
	}
	return bestIdx, bestP
}

func Round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}
