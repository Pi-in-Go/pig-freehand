// SPDX-License-Identifier: MIT

package freehand

import (
	"bytes"
	"encoding/json"
)

type footerUsage struct {
	Input      int `json:"input"`
	Output     int `json:"output"`
	CacheRead  int `json:"cacheRead"`
	CacheWrite int `json:"cacheWrite"`
	Cost       struct {
		Total float64 `json:"total"`
	} `json:"cost"`
}

type footerTotals struct {
	footerUsage
	cacheHit *float64
}

type footerLedger struct {
	processedEntries int
	lastEntry        json.RawMessage
	total            footerTotals
}

func (l *footerLedger) update(entries []json.RawMessage) {
	if l.processedEntries > len(entries) ||
		(l.processedEntries > 0 && !bytes.Equal(l.lastEntry, entries[l.processedEntries-1])) {
		*l = footerLedger{}
	}
	for _, raw := range entries[l.processedEntries:] {
		var entry struct {
			Type    entryKind    `json:"type"`
			Usage   *footerUsage `json:"usage"`
			Message struct {
				Role  messageRole  `json:"role"`
				Usage *footerUsage `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(raw, &entry) != nil {
			continue
		}
		switch entry.Type {
		case entryUsage, entryBranchSummary, entryCompaction:
			l.add(entry.Usage)
		case entryMessage:
			switch entry.Message.Role {
			case roleAssistant:
				l.add(entry.Message.Usage)
				l.total.cacheHit = promptCacheHit(entry.Message.Usage)
			case roleToolResult:
				l.add(entry.Message.Usage)
			}
		}
	}
	l.processedEntries = len(entries)
	if l.processedEntries != 0 {
		l.lastEntry = entries[l.processedEntries-1]
	}
}

func (l *footerLedger) add(usage *footerUsage) {
	if usage == nil {
		return
	}
	l.total.Input += usage.Input
	l.total.Output += usage.Output
	l.total.CacheRead += usage.CacheRead
	l.total.CacheWrite += usage.CacheWrite
	l.total.Cost.Total += usage.Cost.Total
}

func promptCacheHit(usage *footerUsage) *float64 {
	if usage == nil {
		return nil
	}
	prompt := usage.Input + usage.CacheRead + usage.CacheWrite
	if prompt <= 0 {
		return nil
	}
	rate := 100 * float64(usage.CacheRead) / float64(prompt)
	return &rate
}

type footerModel struct {
	id, provider, thinking string
	reasoning, virtual     bool
	subscription           bool
}

type footerRoute struct {
	model, thinking string
}

func routeFromAssistant(message messageMetadata) footerRoute {
	if message.Role != roleAssistant || message.StopReason.failed() {
		return footerRoute{}
	}
	return footerRoute{model: footerLabel(message.Model), thinking: footerLabel(message.ThinkingLevel)}
}

func (m footerModel) label(route footerRoute) string {
	label := m.id
	if label == "" {
		label = "unknown"
	}
	if m.reasoning {
		level := m.thinking
		if level == "" || level == "off" {
			level = "thinking off"
		}
		label += " • " + level
	}
	if m.virtual && route.model != "" {
		label += " → " + route.model
		if route.thinking != "" {
			label += " • " + route.thinking
		}
	}
	return label
}
