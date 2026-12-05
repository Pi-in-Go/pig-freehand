// SPDX-License-Identifier: MIT

package freehand

import (
	"encoding/json"
	"fmt"
	"slices"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

const (
	transcriptEntryType = "pig-freehand/transcript"
	meterEntryType      = "pig-freehand/meter"
)

// A projection identifies the stock history at the point of an accepted edit.
// It references unchanged messages by position and stores changed messages
// inline. This supports reordering without copying the stock transcript.
type transcriptProjection struct {
	HostLen  int                `json:"host_len"`
	HostSHA  string             `json:"host_sha"`
	Messages []projectedMessage `json:"messages"`
}

type projectedMessage struct {
	Index   *int `json:"index,omitempty"`
	Message any  `json:"message,omitempty"`
}

func (s transcriptState) project(host []any) (transcriptProjection, bool) {
	if !matchesHost(host, s.hostLen, s.hostSHA) {
		return transcriptProjection{}, false
	}
	indices := make(map[string]int, s.hostLen)
	for i, item := range host[:s.hostLen] {
		indices[hostDigest([]any{item})] = i
	}
	projection := transcriptProjection{
		HostLen: s.hostLen, HostSHA: s.hostSHA, Messages: make([]projectedMessage, 0, len(s.items)),
	}
	for _, item := range s.items {
		if index, ok := indices[hostDigest([]any{item})]; ok {
			projection.Messages = append(projection.Messages, projectedMessage{Index: &index})
		} else {
			projection.Messages = append(projection.Messages, projectedMessage{Message: item})
		}
	}
	return projection, true
}

func (p transcriptProjection) restore(host []any) ([]any, bool) {
	if !matchesHost(host, p.HostLen, p.HostSHA) {
		return nil, false
	}
	items := make([]any, 0, len(p.Messages)+len(host)-p.HostLen)
	for _, item := range p.Messages {
		if item.Index != nil {
			if *item.Index < 0 || *item.Index >= p.HostLen {
				return nil, false
			}
			items = append(items, host[*item.Index])
		} else if _, ok := item.Message.(map[string]any); ok {
			items = append(items, item.Message)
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

func readStockSession(ctx sdk.Context) (stockSession, error) {
	manager := ctx.SessionManager()
	branch, err := manager.GetBranch(nil)
	if err != nil {
		return stockSession{}, fmt.Errorf("read PiG session branch: %w", err)
	}
	if len(branch) == 0 {
		return stockSession{}, nil
	}
	context, err := manager.BuildSessionContext()
	if err != nil {
		return stockSession{}, fmt.Errorf("build PiG session context: %w", err)
	}
	raw := make([]any, 0, len(context.Messages))
	for _, message := range context.Messages {
		raw = append(raw, message)
	}
	host := visibleHistory(raw)
	session := stockSession{transcript: transcriptState{
		items: host, hostLen: len(host), hostSHA: hostDigest(host),
	}}
	for _, message := range slices.Backward(context.Messages) {
		if route := routeFromAssistant(message); route.model != "" {
			session.route = route
			break
		}
	}
	for _, entry := range slices.Backward(branch) {
		switch entry["customType"] {
		case transcriptEntryType:
			if session.transcript.adopted {
				continue
			}
			var projection transcriptProjection
			if decodeSessionData(entry["data"], &projection) {
				if items, ok := projection.restore(host); ok {
					session.transcript.items = items
					session.transcript.adopted = true
				}
			}
		case meterEntryType:
			if !session.meter.StartedAt.IsZero() {
				continue
			}
			data := entry["data"]
			if entry["type"] == "custom_message" {
				data = entry["details"]
			}
			var meter meterState
			if decodeSessionData(data, &meter) {
				session.meter = meter
			}
		}
	}
	return session, nil
}

func decodeSessionData(data any, dest any) bool {
	if data == nil {
		return false
	}
	raw, err := json.Marshal(data)
	return err == nil && json.Unmarshal(raw, dest) == nil
}
