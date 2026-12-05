// SPDX-License-Identifier: MIT

package freehand

import (
	"encoding/json"
	"slices"
)

type entryKind string

const (
	entryMessage       entryKind = "message"
	entryUsage         entryKind = "usage"
	entryBranchSummary entryKind = "branch_summary"
	entryCompaction    entryKind = "compaction"
	entryCustom        entryKind = "custom"
	entryCustomMessage entryKind = "custom_message"
)

const (
	transcriptEntryType = "pig-freehand/transcript"
	meterEntryType      = "pig-freehand/meter"
	noteEntryType       = "pig-freehand/note"
)

type transcriptProjection struct {
	HostLen  int                `json:"host_len"`
	HostSHA  string             `json:"host_sha"`
	Messages []projectedMessage `json:"messages"`
}

type projectedMessage struct {
	StockIndex    *int               `json:"index,omitempty"`
	EditedMessage *transcriptMessage `json:"message,omitempty"`
}

func (s transcriptState) project(host []transcriptMessage) *transcriptProjection {
	if !matchesHost(host, s.hostLen, s.hostSHA) {
		return nil
	}
	indices := make(map[string]int, s.hostLen)
	for i := range s.hostLen {
		indices[hostDigest(host[i:i+1])] = i
	}
	projection := transcriptProjection{
		HostLen: s.hostLen, HostSHA: s.hostSHA, Messages: make([]projectedMessage, 0, len(s.items)),
	}
	for i, item := range s.items {
		if index, ok := indices[hostDigest(s.items[i:i+1])]; ok {
			projection.Messages = append(projection.Messages, projectedMessage{StockIndex: &index})
		} else {
			projection.Messages = append(projection.Messages, projectedMessage{EditedMessage: &item})
		}
	}
	return &projection
}

func (p transcriptProjection) restore(host []transcriptMessage) ([]transcriptMessage, bool) {
	if p.Messages == nil || !matchesHost(host, p.HostLen, p.HostSHA) {
		return nil, false
	}
	items := make([]transcriptMessage, 0, len(p.Messages)+len(host)-p.HostLen)
	for _, item := range p.Messages {
		if item.StockIndex != nil {
			if *item.StockIndex < 0 || *item.StockIndex >= p.HostLen || item.EditedMessage != nil {
				return nil, false
			}
			items = append(items, host[*item.StockIndex])
		} else if item.EditedMessage != nil {
			items = append(items, *item.EditedMessage)
		} else {
			return nil, false
		}
	}
	return append(items, host[p.HostLen:]...), true
}

type stockSession struct {
	transcript transcriptState
	meter      meterState
	route      footerRoute
}

type savedEntry struct {
	Type       entryKind       `json:"type"`
	CustomType string          `json:"customType"`
	Data       json.RawMessage `json:"data"`
	Details    json.RawMessage `json:"details"`
}

func restoreStockSession(history []transcriptMessage, branch []savedEntry) stockSession {
	host := visibleHistory(history)
	session := stockSession{transcript: newTranscriptState(host)}
	for _, message := range slices.Backward(history) {
		if route := routeFromAssistant(message.meta); route.model != "" {
			session.route = route
			break
		}
	}
	for _, entry := range slices.Backward(branch) {
		switch entry.CustomType {
		case transcriptEntryType:
			if session.transcript.overridesStock {
				continue
			}
			var projection transcriptProjection
			if json.Unmarshal(entry.Data, &projection) == nil {
				if items, ok := projection.restore(host); ok {
					session.transcript.items = items
					session.transcript.overridesStock = true
				}
			}
		case meterEntryType:
			if !session.meter.StartedAt.IsZero() {
				continue
			}
			data := entry.Data
			if entry.Type == entryCustomMessage {
				data = entry.Details
			}
			var meter meterState
			if json.Unmarshal(data, &meter) == nil {
				session.meter = meter
			}
		}
	}
	return session
}
