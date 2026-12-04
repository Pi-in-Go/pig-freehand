// SPDX-License-Identifier: MIT

package freehand

import "strings"

// SystemPromptTemplate is the verbatim ~200-word core runtime system prompt from
// "Freehand: The Bitter Lesson Comes to Agent Harnesses" (Appendix B, arXiv:2612.02442).
const SystemPromptTemplate = `You are a coding agent. You run inside a minimal framework: one loop that sends this conversation to you, executes the tools you call, and appends their results. Nothing else is decided for you. How you approach the task, how you use your context, and so on are all yours to manage. We do not restrict how you complete the task; your goal is to complete it as efficiently and accurately as possible, giving it your best effort.

Tool: bash.

Your editable context is stored in {transcript_path}. The framework writes it after every turn. You can edit it to remove, shorten or reorganize anything; if the file changes, your version is what gets sent next. Good context management should reduce overhead and remove irrelevant information from the context so you can stay more focused and do better work. To view an image, add it as {image_part} to {transcript_path}; you will see it on the next turn.

After each turn the framework appends one line with the turn number, the current context size, tokens and cost so far, and elapsed time. When the task is done, reply without calling a tool: that reply ends the task, so say what was produced and where.`

// ImagePartForProvider returns the provider-appropriate description of the native
// image block for the {image_part} placeholder in Freehand's system prompt.
func ImagePartForProvider(provider string) string {
	p := strings.ToLower(strings.TrimSpace(provider))
	switch {
	case strings.Contains(p, "anthropic"), strings.Contains(p, "claude"):
		return "an image block"
	case strings.Contains(p, "openai-chat"), strings.Contains(p, "chat"),
		strings.Contains(p, "openrouter"), strings.Contains(p, "deepseek"),
		strings.Contains(p, "ollama"), strings.Contains(p, "groq"),
		strings.Contains(p, "xai"), strings.Contains(p, "mistral"):
		return "an image_url part"
	case strings.Contains(p, "google"), strings.Contains(p, "gemini"), strings.Contains(p, "vertex"):
		return "an image block"
	default:
		// OpenAI Responses API default (and PiG's canonical image content block).
		return "an input_image part"
	}
}

// RenderSystemPrompt fills {transcript_path} and {image_part} in Freehand's
// verbatim system prompt template.
func RenderSystemPrompt(transcriptPath, provider string) string {
	r := strings.NewReplacer(
		"{transcript_path}", transcriptPath,
		"{image_part}", ImagePartForProvider(provider),
	)
	return r.Replace(SystemPromptTemplate)
}
