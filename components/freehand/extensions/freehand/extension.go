// SPDX-License-Identifier: MIT

package freehand

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

type runtimeOptions struct {
	enhanced    bool
	now         func() time.Time
	scratchRoot string
	configPath  string
}

// Extension registers Freehand with PiG.
func Extension() *sdk.Extension {
	return newExtension(runtimeOptions{})
}

// EnhancedExtension preserves PiG's project, skill, and extension instructions.
func EnhancedExtension() *sdk.Extension {
	return newExtension(runtimeOptions{enhanced: true})
}

func newExtension(opts runtimeOptions) *sdk.Extension {
	if opts.now == nil {
		opts.now = time.Now
	}

	rt := &runtimeState{opts: opts}

	name := "freehand"
	if opts.enhanced {
		name = "freehand-enhanced"
	}
	ext := sdk.New(name)
	rt.registerTools(ext)
	rt.registerLifecycle(ext)
	rt.registerCommands(ext)
	return ext
}

type runtimeState struct {
	opts runtimeOptions

	mu                    sync.Mutex
	cwd                   string
	sessionDir            string
	sessionErr            error
	configPath            string
	cfg                   config
	transcript            *transcriptManager
	meter                 meterState
	pendingNotes          []string
	callSeq               int
	modelName             string
	retryNote             string
	responseCode          int
	originalHistoryTokens int
	contextSystemTokens   int
	footerLedger          footerLedger
	footerModel           footerModel
	footerRoute           footerRoute
}

func (s *runtimeState) startSession(ctx sdk.Context) error {
	stock, err := readStockSession(ctx)
	if err != nil {
		return err
	}
	configPath := s.opts.configPath
	if configPath == "" {
		home, err := ctx.ConfigHome()
		if err != nil {
			return err
		}
		configPath = filepath.Join(home, "freehand.json")
	}
	root := s.opts.scratchRoot
	if root == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			return err
		}
		root = filepath.Join(cache, "pig-freehand")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.removeScratch(); err != nil {
		return fmt.Errorf("remove previous Freehand scratch directory: %w", err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return fmt.Errorf("create Freehand cache directory: %w", err)
	}
	dir, err := os.MkdirTemp(root, "session-")
	if err != nil {
		return fmt.Errorf("create Freehand scratch directory: %w", err)
	}
	s.sessionDir = dir
	s.transcript = &transcriptManager{path: filepath.Join(dir, transcriptFilename)}
	if err := s.transcript.save(stock.transcript); err != nil {
		return errors.Join(fmt.Errorf("initialize the Freehand transcript: %w", err), s.removeScratch())
	}
	s.cwd = ctx.Cwd()
	s.configPath = configPath
	cfg, warn := loadConfig(configPath, s.cwd)
	s.cfg = cfg
	s.meter = stock.meter
	if s.meter.StartedAt.IsZero() {
		s.meter = newMeterState(s.opts.now())
	}
	if cfg.ContextWindow > 0 {
		s.meter.ContextWindow = cfg.ContextWindow
	}
	s.pendingNotes = nil
	if warn != "" {
		s.pendingNotes = append(s.pendingNotes, warn)
	}
	s.callSeq = 0
	s.retryNote = ""
	s.responseCode = 0
	s.originalHistoryTokens = 0
	s.contextSystemTokens = 0
	s.footerLedger = footerLedger{}
	s.footerRoute = stock.route
	return nil
}

func (s *runtimeState) removeScratch() error {
	if s.sessionDir != "" {
		if err := os.RemoveAll(s.sessionDir); err != nil {
			return err
		}
	}
	s.sessionDir = ""
	s.transcript = nil
	return nil
}

func (s *runtimeState) requireSession() error {
	if s.sessionErr != nil {
		return s.sessionErr
	}
	if s.transcript == nil {
		return errors.New("freehand session is not active")
	}
	return nil
}

func (s *runtimeState) registerLifecycle(ext *sdk.Extension) {
	onPiGSignal(ext, sdk.EventSessionStart, func(ctx sdk.Context) error {
		err := s.startSession(ctx)
		usage := readContextUsage(ctx)
		model := readFooterModel(ctx)
		s.mu.Lock()
		s.sessionErr = err
		s.modelName = ctx.Model()
		s.footerModel = model
		if s.cfg.ContextWindow == 0 && usage.window > 0 {
			s.meter.ContextWindow = usage.window
		}
		s.mu.Unlock()

		if err != nil {
			return err
		}
		if s.opts.enhanced {
			tools, err := ctx.GetActiveTools()
			if err != nil {
				return err
			}
			if !slices.Contains(tools, "codemode") {
				ctx.SetActiveTools(append(tools, "codemode"))
			}
		}
		s.refreshFooter(ctx)
		return nil
	})
	onPiGSignal(ext, sdk.EventSessionShutdown, func(ctx sdk.Context) error {
		s.mu.Lock()
		err := s.removeScratch()
		s.mu.Unlock()

		if ctx.Mode() == "tui" && ctx.HasUI() {
			_ = ctx.SetFooterRenderer(nil)
		}
		return err
	})
	onPiGSignal(ext, sdk.EventSessionTree, s.restoreStockBranch)
	registerCompactionCancellation(ext)

	onPiGSignal(ext, sdk.EventModelSelect, func(ctx sdk.Context) error {
		usage := readContextUsage(ctx)
		model := readFooterModel(ctx)
		s.mu.Lock()
		s.modelName = ctx.Model()
		s.footerModel = model
		s.meter.ContextWindow = s.cfg.ContextWindow
		if s.meter.ContextWindow == 0 {
			s.meter.ContextWindow = usage.window
		}
		s.mu.Unlock()
		s.refreshFooter(ctx)
		return nil
	})
	onPiGSignal(ext, sdk.EventSessionInfoChanged, func(ctx sdk.Context) error {
		s.refreshFooter(ctx)
		return nil
	})
	onPiGSignal(ext, sdk.EventTurnStart, func(_ sdk.Context) error {
		s.mu.Lock()
		s.meter.Turn++
		s.mu.Unlock()
		return nil
	})
	onPiGSignal(ext, sdk.EventAgentSettled, func(ctx sdk.Context) error {
		s.refreshFooter(ctx)
		return nil
	})
	s.registerContextEvents(ext)
	s.registerModelEvents(ext)
	ext.OnEvent(sdk.EventBeforeAgentStart, s.onBeforeAgentStart)
}

func (s *runtimeState) prepareSystemPrompt(model string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.requireSession(); err != nil {
		return "", err
	}
	if model != "" {
		s.modelName = model
	}
	cfg, warning := loadConfig(s.configPath, s.cwd)
	if warning == "" {
		s.cfg = cfg
		if cfg.ContextWindow > 0 {
			s.meter.ContextWindow = cfg.ContextWindow
		}
	} else if !slices.Contains(s.pendingNotes, warning) {
		s.pendingNotes = append(s.pendingNotes, warning)
	}
	return renderSystemPrompt(s.transcript.path), nil
}

func (s *runtimeState) recordAssistantMessage(message messageMetadata, usage *messageUsage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	model := message.Model
	if model == "" {
		model = s.modelName
	}
	if usage != nil {
		s.meter.recordMessageUsage(*usage, model, s.cfg.PricingPerToken)
	}
	if route := routeFromAssistant(message); route.model != "" {
		s.footerRoute = route
	}
}

func (s *runtimeState) registerCommands(ext *sdk.Extension) {
	ext.RegisterCommand("freehand", sdk.CommandOptions{
		Description: "Inspect Freehand harness status, transcript.json path, or reset the session meter",
		Handler: func(ctx sdk.Context, args string) error {
			sub := strings.ToLower(strings.TrimSpace(args))
			s.mu.Lock()
			if err := s.requireSession(); err != nil {
				s.mu.Unlock()
				return err
			}
			sessionDir := s.sessionDir
			transcriptPath := s.transcript.path
			cfg := s.cfg
			meter := s.meter
			now := s.opts.now()
			s.mu.Unlock()

			switch sub {
			case "", "status":
				msg := fmt.Sprintf(
					"%s\nsession: %s | transcript: %s | edits: %d | default timeout: %ds",
					meter.statusLine(now),
					sessionDir,
					transcriptPath,
					meter.ContextEdits,
					cfg.bashTimeoutS(),
				)
				ctx.Notify(msg, "info")
			case "transcript":
				ctx.Notify("Editable transcript: "+transcriptPath, "info")
			case "reset-meter":
				s.mu.Lock()
				comparison := s.meter.ContextComparison
				window := s.meter.ContextWindow
				s.meter = newMeterState(s.opts.now())
				s.meter.ContextComparison = comparison
				s.meter.ContextWindow = window
				meter := s.meter
				s.mu.Unlock()
				if err := ctx.AppendEntry(meterEntryType, meter); err != nil {
					return err
				}
				s.refreshFooter(ctx)
				ctx.Notify("Freehand meter reset.", "info")
			default:
				ctx.Notify("Usage: /freehand [status | transcript | reset-meter]", "info")
			}
			return nil
		},
	})
}
