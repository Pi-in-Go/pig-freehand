// SPDX-License-Identifier: MIT

package freehand

import (
	"encoding/json"
	"fmt"
	"os/user"
	"strings"

	sdk "github.com/MichaelKinsy/PiG/extensions/sdk"
)

const bashToolName = "bash"

type bashArguments struct {
	Command     string       `json:"command"`
	Description string       `json:"description"`
	Timeout     *json.Number `json:"timeout_s"`
}

type bashDetails struct {
	ExitCode    int    `json:"exitCode"`
	TimedOut    bool   `json:"timedOut"`
	TimeoutS    int    `json:"timeoutS"`
	DurationMS  int64  `json:"durationMs"`
	Truncated   bool   `json:"truncated"`
	SavedOutput string `json:"savedOutput"`
}

func currentUsername() string {
	if current, err := user.Current(); err == nil && strings.TrimSpace(current.Username) != "" {
		return current.Username
	}
	return "user"
}

func (s *runtimeState) registerTools(ext *sdk.Extension) {
	timeoutDescription := fmt.Sprintf("default %d, range %d-%d", defaultBashTimeoutS, minBashTimeoutS, maxBashTimeoutS)
	description := fmt.Sprintf(
		"Run a bash command (bash -lc) as %s in the session working directory. "+
			"Returns combined stdout+stderr and the exit code; the process group is killed after timeout_s seconds (%s). "+
			"For a job that should keep running, start it detached and log to a file: nohup CMD > LOG 2>&1 & then read LOG later.",
		currentUsername(), timeoutDescription,
	)
	type property struct {
		Type        string `json:"type"`
		Description string `json:"description"`
	}
	ext.RegisterTool(sdk.ToolDefinition{
		Name:          bashToolName,
		Label:         bashToolName,
		Description:   description,
		ExecutionMode: "sequential",
		Parameters: sdk.Schema{
			"type": "object",
			"properties": map[string]property{
				"command":     {Type: "string", Description: "Bash command to execute via bash -lc."},
				"timeout_s":   {Type: "integer", Description: "Seconds before the command process group is killed (" + timeoutDescription + ")."},
				"description": {Type: "string", Description: "Briefly describe what the command does, in the user's language."},
			},
			"required":             []string{"command", "description"},
			"additionalProperties": false,
		},
		Execute: s.executeBash,
	})
	ext.SetToolRenderers(bashToolName, sdk.ToolRenderers{Call: renderBashCall})
}

func (s *runtimeState) executeBash(ctx sdk.Context, params map[string]any) (any, error) {
	args, err := decodePiG[bashArguments](params)
	if err != nil {
		return sdk.ToolResult{Content: fmt.Sprintf("bash: invalid arguments: %v", err), IsError: true}, nil
	}
	if strings.TrimSpace(args.Command) == "" {
		return sdk.ToolResult{Content: "bash: missing or empty command; nothing was run", IsError: true}, nil
	}
	var timeout int
	if args.Timeout != nil {
		timeout, err = parseTimeoutSeconds(*args.Timeout)
		if err != nil {
			return sdk.ToolResult{Content: "bash: " + err.Error(), IsError: true}, nil
		}
	}
	command, err := s.prepareBash(args.Command, ctx.Cwd(), timeout)
	if err != nil {
		return nil, err
	}
	result := command.run(ctx.Done())
	return sdk.ToolResult{
		Content: formatBashResult(result),
		IsError: result.ExitCode != 0 || result.outputErr != nil,
		Details: bashDetails{
			ExitCode:    result.ExitCode,
			TimedOut:    result.TimedOut,
			TimeoutS:    result.TimeoutS,
			DurationMS:  result.Duration.Milliseconds(),
			Truncated:   result.Truncated,
			SavedOutput: result.SavedOutput,
		},
	}, nil
}

func (s *runtimeState) prepareBash(command, cwd string, timeout int) (bashCommand, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.requireSession(); err != nil {
		return bashCommand{}, err
	}
	workdir := s.cfg.Workdir
	if strings.TrimSpace(workdir) == "" {
		workdir = cwd
	}
	if timeout == 0 {
		timeout = s.cfg.bashTimeoutS()
	}
	s.callSeq++
	return bashCommand{
		command:        command,
		workdir:        workdir,
		sessionDir:     s.sessionDir,
		timeoutS:       timeout,
		maxOutputChars: s.cfg.maxOutputChars(),
		logPattern:     fmt.Sprintf("turn_%04d_call_%02d_*.txt", s.meter.Turn, s.callSeq),
	}, nil
}
