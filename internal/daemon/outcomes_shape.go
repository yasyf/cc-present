package daemon

import (
	"encoding/json"
	"strconv"

	"github.com/yasyf/cc-present/internal/doc"
	"github.com/yasyf/cc-present/internal/state"
)

// WithRev sets the top-level "rev" field on a JSON object to rev.
func WithRev(raw json.RawMessage, rev int64) (json.RawMessage, error) {
	if raw == nil {
		return nil, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	m["rev"] = json.RawMessage(strconv.FormatInt(rev, 10))
	return json.Marshal(m)
}

func withOwners(raw json.RawMessage, owners map[string]string) (json.RawMessage, error) {
	if len(owners) == 0 {
		return raw, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(owners)
	if err != nil {
		return nil, err
	}
	m["owners"] = encoded
	return json.Marshal(m)
}

func withRetired(raw json.RawMessage, retired []string) (json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if retired == nil {
		retired = []string{}
	}
	ids, err := json.Marshal(retired)
	if err != nil {
		return nil, err
	}
	m["retired"] = ids
	return json.Marshal(m)
}

// ShapeState attaches retired ids, nested replies, and owners to a reduced
// state read, optionally narrowing to block and stripping document bodies.
func ShapeState(read OutcomesRead, show *BlockShow, block string, noDoc bool) (json.RawMessage, error) {
	raw, err := withRetired(read.State, read.Retired)
	if err != nil {
		return nil, err
	}
	if raw, err = NestReplies(raw); err != nil {
		return nil, err
	}
	if block == "" {
		return withOwners(raw, read.Owners)
	}
	if raw, err = FilterBlock(raw, block, *show); err != nil {
		return nil, err
	}
	if noDoc {
		return StripDocs(raw)
	}
	return raw, nil
}

type threadedNote struct {
	state.Feedback
	Replies []state.Reply `json:"replies,omitempty"`
}

// NestReplies folds replies referencing a feedback note into that note's
// replies slice, leaving only unthreaded replies at the block level.
func NestReplies(raw json.RawMessage) (json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	var in map[string]json.RawMessage
	if err := json.Unmarshal(m["interactions"], &in); err != nil {
		return nil, err
	}
	var feedback map[string][]threadedNote
	if err := json.Unmarshal(in["feedback"], &feedback); err != nil {
		return nil, err
	}
	var replies map[string][]state.Reply
	if err := json.Unmarshal(in["replies"], &replies); err != nil {
		return nil, err
	}
	notes := map[string]*threadedNote{}
	for _, list := range feedback {
		for i := range list {
			notes[list[i].ID] = &list[i]
		}
	}
	for block, list := range replies {
		var loose []state.Reply
		for _, r := range list {
			if note, ok := notes[r.Re]; ok {
				note.Replies = append(note.Replies, r)
				continue
			}
			loose = append(loose, r)
		}
		if loose == nil {
			delete(replies, block)
			continue
		}
		replies[block] = loose
	}
	var err error
	if in["feedback"], err = json.Marshal(feedback); err != nil {
		return nil, err
	}
	if in["replies"], err = json.Marshal(replies); err != nil {
		return nil, err
	}
	if m["interactions"], err = json.Marshal(in); err != nil {
		return nil, err
	}
	return json.Marshal(m)
}

// StripDocs removes the top-level doc from a reduced state and replaces each
// closed round's blocks with their blockIds.
func StripDocs(raw json.RawMessage) (json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	delete(m, "doc")
	rounds, err := mapHistory(m["rounds"], func(r map[string]json.RawMessage) error {
		var blocks []struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(r["blocks"], &blocks); err != nil {
			return err
		}
		ids := make([]string, len(blocks))
		for i, b := range blocks {
			ids[i] = b.ID
		}
		idsJSON, err := json.Marshal(ids)
		if err != nil {
			return err
		}
		delete(r, "blocks")
		r["blockIds"] = idsJSON
		return nil
	})
	if err != nil {
		return nil, err
	}
	m["rounds"] = rounds
	return json.Marshal(m)
}

func mapHistory(raw json.RawMessage, fn func(map[string]json.RawMessage) error) (json.RawMessage, error) {
	var rounds map[string]json.RawMessage
	if err := json.Unmarshal(raw, &rounds); err != nil {
		return nil, err
	}
	var history []map[string]json.RawMessage
	if err := json.Unmarshal(rounds["history"], &history); err != nil {
		return nil, err
	}
	for _, r := range history {
		if err := fn(r); err != nil {
			return nil, err
		}
	}
	historyJSON, err := json.Marshal(history)
	if err != nil {
		return nil, err
	}
	rounds["history"] = historyJSON
	return json.Marshal(rounds)
}

// FilterBlock narrows a reduced state to block id and its enclosing card from
// show, attaching onBoard and answers.
func FilterBlock(raw json.RawMessage, id string, show BlockShow) (json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	var dd doc.Doc
	if err := json.Unmarshal(m["doc"], &dd); err != nil {
		return nil, err
	}
	dd.Blocks = []doc.Block{}
	ids, topID := []string{id}, id
	if string(show.Top) != "null" {
		top, err := doc.DecodeStoredBlock(show.Top)
		if err != nil {
			return nil, err
		}
		dd.Blocks, topID = []doc.Block{top}, top.BlockID()
		if topID == id {
			for _, c := range doc.Children(top) {
				ids = append(ids, c.BlockID())
			}
		}
	}
	docJSON, err := json.Marshal(&dd)
	if err != nil {
		return nil, err
	}
	m["doc"] = docJSON
	if inter, ok := m["interactions"]; ok {
		filtered, err := filterInteractions(inter, ids)
		if err != nil {
			return nil, err
		}
		m["interactions"] = filtered
	}
	rounds, err := mapHistory(m["rounds"], func(r map[string]json.RawMessage) error {
		var blocks []json.RawMessage
		if err := json.Unmarshal(r["blocks"], &blocks); err != nil {
			return err
		}
		keptBlocks := make([]json.RawMessage, 0, 1)
		for _, b := range blocks {
			var head struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(b, &head); err != nil {
				return err
			}
			if head.ID == topID {
				keptBlocks = append(keptBlocks, b)
			}
		}
		blocksJSON, err := json.Marshal(keptBlocks)
		if err != nil {
			return err
		}
		r["blocks"] = blocksJSON
		return filterKeyed(r, ids)
	})
	if err != nil {
		return nil, err
	}
	m["rounds"] = rounds
	if m["onBoard"], err = json.Marshal(show.OnBoard); err != nil {
		return nil, err
	}
	if m["answers"], err = json.Marshal(show.Events); err != nil {
		return nil, err
	}
	return json.Marshal(m)
}

func filterInteractions(raw json.RawMessage, ids []string) (json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	if err := filterKeyed(m, ids); err != nil {
		return nil, err
	}
	return json.Marshal(m)
}

func filterKeyed(m map[string]json.RawMessage, ids []string) error {
	for _, key := range []string{"decisions", "choices", "inputs", "packs", "feedback", "replies", "annotations", "triage", "viewed"} {
		sub, ok := m[key]
		if !ok {
			continue
		}
		filtered, err := filterMapByKey(sub, ids)
		if err != nil {
			return err
		}
		m[key] = filtered
	}
	return nil
}

func filterMapByKey(raw json.RawMessage, ids []string) (json.RawMessage, error) {
	var mm map[string]json.RawMessage
	if err := json.Unmarshal(raw, &mm); err != nil {
		return nil, err
	}
	out := map[string]json.RawMessage{}
	for _, id := range ids {
		if v, ok := mm[id]; ok {
			out[id] = v
		}
	}
	return json.Marshal(out)
}
