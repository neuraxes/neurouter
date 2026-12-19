// Copyright 2024 Neurouter Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//   http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package google

import (
	"encoding/base64"
	"encoding/json"
	"strings"

	"google.golang.org/genai"

	v1 "github.com/neuraxes/neurouter/api/neurouter/v1"
	"github.com/neuraxes/neurouter/internal/biz/entity"
	"github.com/neuraxes/neurouter/internal/util"
)

// Gemini requires the function name on every function response, but a ToolResult
// carries only the id of the call it answers. The name is therefore packed into
// that id, ahead of the call id Gemini assigns when it issues parallel calls. A
// function name cannot contain a colon, so the first one separates the two.
const googleToolUseIDSeparator = ":"

func (r *upstream) convertRequestToGoogle(
	req *entity.ChatRequest,
) (messages []*genai.Content, config *genai.GenerateContentConfig) {
	config = &genai.GenerateContentConfig{
		SystemInstruction: r.convertSystemInstructionToGoogle(req.Messages),
		Tools:             convertToolsToGoogle(req.Tools),
	}
	convertGenerationConfigToGoogle(req.Config, config)

	for _, msg := range req.Messages {
		if msg.Role == v1.Role_ROLE_SYSTEM && !r.config.SystemAsUser {
			continue
		}
		converted := convertMessageToGoogleContent(msg)
		if len(converted.Parts) > 0 || len(msg.Contents) == 0 {
			messages = append(messages, converted)
		}
	}
	return
}

func convertGenerationConfigToGoogle(config *v1.GenerationConfig, googleConfig *genai.GenerateContentConfig) {
	if config == nil || googleConfig == nil {
		return
	}
	if config.MaxTokens != nil {
		googleConfig.MaxOutputTokens = util.ClampInt32(*config.MaxTokens)
	}
	if config.Temperature != nil {
		googleConfig.Temperature = config.Temperature
	}
	if config.TopP != nil {
		googleConfig.TopP = config.TopP
	}
	if config.TopK != nil {
		googleConfig.TopK = new(float32(*config.TopK))
	}
	if c := config.ReasoningConfig; c != nil {
		googleConfig.ThinkingConfig = &genai.ThinkingConfig{}
		if c.Effort == v1.ReasoningEffort_REASONING_EFFORT_NONE {
			// Explicitly turn thinking off on models that allow a zero budget.
			googleConfig.ThinkingConfig.ThinkingBudget = new(int32(0))
		} else {
			googleConfig.ThinkingConfig.IncludeThoughts = true
			if c.Effort > v1.ReasoningEffort_REASONING_EFFORT_NONE {
				googleConfig.ThinkingConfig.ThinkingLevel = convertReasoningEffortToGoogleThinkingLevel(c.Effort)
			}
			if c.TokenBudget != 0 {
				googleConfig.ThinkingConfig.ThinkingBudget = new(util.ClampUint32ToInt32(c.TokenBudget))
			}
		}
	}
	if len(config.StopSequences) > 0 {
		googleConfig.StopSequences = config.StopSequences
	}
}

func convertToolsToGoogle(tools []*v1.Tool) []*genai.Tool {
	if len(tools) == 0 {
		return nil
	}
	var functionDecls []*genai.FunctionDeclaration
	for _, tool := range tools {
		switch t := tool.Tool.(type) {
		case *v1.Tool_Function_:
			var parametersJSONSchema any
			if schema := t.Function.GetInputSchema(); schema != nil {
				parametersJSONSchema = schema.AsMap()
			}
			functionDecls = append(functionDecls, &genai.FunctionDeclaration{
				Name:                 t.Function.GetName(),
				Description:          t.Function.GetDescription(),
				ParametersJsonSchema: parametersJSONSchema,
			})
		case *v1.Tool_Custom_, *v1.Tool_Builtin_:
			continue
		}
	}
	if len(functionDecls) == 0 {
		return nil
	}
	return []*genai.Tool{{FunctionDeclarations: functionDecls}}
}

func (r *upstream) convertSystemInstructionToGoogle(messages []*v1.Message) (content *genai.Content) {
	if r.config.SystemAsUser {
		return
	}
	content = &genai.Content{}
	for _, msg := range messages {
		if msg.Role == v1.Role_ROLE_SYSTEM {
			for _, c := range msg.Contents {
				part := convertContentToGooglePart(c)
				if part != nil {
					content.Parts = append(content.Parts, part)
				}
			}
		}
	}
	if len(content.Parts) == 0 {
		return nil
	}
	return
}

func convertMessageToGoogleContent(msg *v1.Message) *genai.Content {
	var parts []*genai.Part
	for _, content := range msg.Contents {
		if part := convertContentToGooglePart(content); part != nil {
			if content.Signature != "" {
				sig, err := base64.StdEncoding.DecodeString(content.Signature)
				if err == nil {
					part.ThoughtSignature = sig
				}
			}
			parts = append(parts, part)
		}
	}

	role := ""
	switch msg.Role {
	case v1.Role_ROLE_SYSTEM:
		role = "user" // Google AI doesn't support system role, use user role instead
	case v1.Role_ROLE_USER:
		role = "user"
	case v1.Role_ROLE_MODEL:
		role = "model"
	}

	return &genai.Content{
		Parts: parts,
		Role:  role,
	}
}

// toolUseIDFromGoogle builds the handle a client uses to answer a function call.
func toolUseIDFromGoogle(call *genai.FunctionCall) string {
	if call.ID == "" {
		return call.Name
	}
	return call.Name + googleToolUseIDSeparator + call.ID
}

// splitToolUseID unpacks what toolUseIDFromGoogle built. An id from another
// provider has no separator and is read as a bare function name, which is the
// best guess available for a conversation replayed across providers.
func splitToolUseID(toolUseID string) (name, id string) {
	name, id, _ = strings.Cut(toolUseID, googleToolUseIDSeparator)
	return
}

func convertContentToGooglePart(content *v1.Content) *genai.Part {
	// Thought summaries are not replayed, except when one carries a thought
	// signature that Gemini needs to restore thinking context across turns.
	if content.IsReasoning() && content.Signature == "" {
		return nil
	}

	var part *genai.Part
	switch c := content.Content.(type) {
	case *v1.Content_Text:
		part = genai.NewPartFromText(c.Text.GetText())
	case *v1.Content_Image:
		part = convertImageToGooglePart(c.Image)
	case *v1.Content_ToolUse:
		if c.ToolUse.GetType() == v1.ToolType_TOOL_TYPE_CUSTOM || c.ToolUse.GetType() == v1.ToolType_TOOL_TYPE_BUILTIN {
			return nil
		}
		textualInput := c.ToolUse.GetTextualInput()

		var args map[string]any
		if textualInput != "" {
			if err := json.Unmarshal([]byte(textualInput), &args); err != nil {
				args = map[string]any{
					"args": textualInput,
				}
			}
		}

		_, id := splitToolUseID(c.ToolUse.Id)
		part = &genai.Part{FunctionCall: &genai.FunctionCall{
			ID:   id,
			Name: c.ToolUse.Name,
			Args: args,
		}}
	case *v1.Content_ToolResult:
		if c.ToolResult.GetType() == v1.ToolType_TOOL_TYPE_CUSTOM ||
			c.ToolResult.GetType() == v1.ToolType_TOOL_TYPE_BUILTIN {
			return nil
		}
		part = convertToolResultToGooglePart(c.ToolResult)
	default:
		return nil
	}

	if part != nil && content.IsReasoning() {
		part.Thought = true
	}
	return part
}

func convertImageToGooglePart(image *v1.Image) *genai.Part {
	mimeType := image.MimeType
	switch source := image.Source.(type) {
	case *v1.Image_Url:
		return genai.NewPartFromURI(source.Url, mimeType)
	case *v1.Image_Data:
		if mimeType == "" {
			mimeType = util.InferImageMimeType(source.Data)
		}
		return genai.NewPartFromBytes(source.Data, mimeType)
	case *v1.Image_Base64:
		data, err := base64.StdEncoding.DecodeString(source.Base64)
		if err != nil {
			return nil
		}
		if mimeType == "" {
			mimeType = util.InferImageMimeType(data)
		}
		return genai.NewPartFromBytes(data, mimeType)
	default:
		return nil
	}
}

func convertToolResultToGooglePart(result *v1.ToolResult) *genai.Part {
	var textParts strings.Builder
	var mediaParts []*genai.FunctionResponsePart
	for _, out := range result.GetOutputs() {
		switch o := out.Output.(type) {
		case *v1.ToolResult_Output_Text:
			textParts.WriteString(o.Text)
		case *v1.ToolResult_Output_Image:
			if p := convertImageToGooglePart(o.Image); p != nil && p.InlineData != nil {
				mediaParts = append(mediaParts, &genai.FunctionResponsePart{
					InlineData: &genai.FunctionResponseBlob{
						MIMEType: p.InlineData.MIMEType,
						Data:     p.InlineData.Data,
					},
				})
			}
		}
	}

	var response map[string]any
	if textualOutput := textParts.String(); textualOutput != "" {
		if err := json.Unmarshal([]byte(textualOutput), &response); err != nil {
			response = map[string]any{
				"result": textualOutput,
			}
		}
	}

	name, id := splitToolUseID(result.Id)
	return &genai.Part{FunctionResponse: &genai.FunctionResponse{
		ID:       id,
		Name:     name,
		Response: response,
		Parts:    mediaParts,
	}}
}

func convertMessageFromGoogleContent(content *genai.Content) *v1.Message {
	message := &v1.Message{
		Role: v1.Role_ROLE_MODEL,
	}

	for _, part := range content.Parts {
		var content *v1.Content

		if part.Text != "" {
			phase := v1.ContentPhase_CONTENT_PHASE_NORMAL
			if part.Thought {
				phase = v1.ContentPhase_CONTENT_PHASE_REASONING
			}
			content = &v1.Content{
				Phase:   phase,
				Content: v1.NewTextContent(part.Text),
			}
		} else if part.FunctionCall != nil {
			args, err := json.Marshal(part.FunctionCall.Args)
			if err != nil {
				continue
			}
			content = &v1.Content{
				Content: &v1.Content_ToolUse{
					ToolUse: &v1.ToolUse{
						Id:   toolUseIDFromGoogle(part.FunctionCall),
						Name: part.FunctionCall.Name,
						Type: v1.ToolType_TOOL_TYPE_FUNCTION,
						Inputs: []*v1.ToolUse_Input{
							{
								Input: &v1.ToolUse_Input_Text{
									Text: string(args),
								},
							},
						},
					},
				},
			}
		}

		if content == nil {
			continue
		}

		if len(part.ThoughtSignature) > 0 {
			content.Signature = base64.StdEncoding.EncodeToString(part.ThoughtSignature)
		}

		message.Contents = append(message.Contents, content)
	}

	return message
}

func (c *googleChatStreamClient) convertStreamResponseFromGoogle(
	resp *genai.GenerateContentResponse,
) []*entity.ChatEvent {
	candidate := resp.Candidates[0]
	var events []*entity.ChatEvent

	if !c.messageStarted {
		c.messageStarted = true
		events = append(events, c.newChatEvent(v1.NewMessageStartEvent(resp.ResponseID, resp.ModelVersion)))
	}

	for _, part := range candidate.Content.Parts {
		phase := v1.ContentPhase_CONTENT_PHASE_NORMAL
		if part.Thought {
			phase = v1.ContentPhase_CONTENT_PHASE_REASONING
		}

		switch {
		case part.Text != "":
			index := c.openTextBlock(&events, phase)
			events = append(events, c.newChatEvent(v1.NewContentDeltaTextEvent(index, part.Text)))
			if len(part.ThoughtSignature) > 0 {
				events = append(
					events,
					c.newChatEvent(
						v1.NewContentDeltaSignatureEvent(
							index,
							base64.StdEncoding.EncodeToString(part.ThoughtSignature),
						),
					),
				)
			}

		case part.FunctionCall != nil:
			args, err := json.Marshal(part.FunctionCall.Args)
			if err != nil {
				continue
			}
			c.closeOpenBlock(&events)
			index := c.nextIndex
			c.nextIndex++
			events = append(
				events,
				c.newChatEvent(
					v1.NewContentStartToolUseEvent(
						index,
						toolUseIDFromGoogle(part.FunctionCall),
						part.FunctionCall.Name,
					),
				),
			)
			events = append(events, c.newChatEvent(v1.NewContentDeltaToolInputTextEvent(index, string(args))))
			if len(part.ThoughtSignature) > 0 {
				events = append(
					events,
					c.newChatEvent(
						v1.NewContentDeltaSignatureEvent(
							index,
							base64.StdEncoding.EncodeToString(part.ThoughtSignature),
						),
					),
				)
			}
			events = append(events, c.newChatEvent(v1.NewContentStopEvent(index)))
		}
	}

	if statistics := convertStatisticsFromGoogle(resp.UsageMetadata); statistics != nil {
		c.lastUsage = statistics.Usage
	}

	if candidate.FinishReason != "" {
		c.closeOpenBlock(&events)
		stop := c.newChatEvent(
			v1.NewMessageStopEvent(convertStatusFromGoogle(candidate.FinishReason, candidate.Content)),
		)
		stop.Usage = c.lastUsage
		events = append(events, stop)
	}

	return events
}

func (c *googleChatStreamClient) newChatEvent(event v1.ChatEventPayload) *entity.ChatEvent {
	return v1.NewChatEvent(c.req.GetId(), event)
}

func (c *googleChatStreamClient) closeOpenBlock(events *[]*entity.ChatEvent) {
	if c.hasOpen {
		*events = append(*events, c.newChatEvent(v1.NewContentStopEvent(c.openIndex)))
		c.hasOpen = false
	}
}

// openTextBlock ensures a streamable text block of the given phase is open,
// reusing the current one when the phase matches and closing it otherwise.
func (c *googleChatStreamClient) openTextBlock(events *[]*entity.ChatEvent, phase v1.ContentPhase) uint32 {
	if c.hasOpen && c.openPhase == phase {
		return c.openIndex
	}
	c.closeOpenBlock(events)

	index := c.nextIndex
	c.nextIndex++
	c.hasOpen = true
	c.openPhase = phase
	c.openIndex = index
	*events = append(*events, c.newChatEvent(v1.NewContentStartTextEvent(index, phase)))
	return index
}

func convertStatusFromGoogle(reason genai.FinishReason, content *genai.Content) v1.ChatStatus {
	// Google returns Stop for completed turns and tool calls, so inspect content first.
	if reason == genai.FinishReasonStop && content != nil {
		for _, part := range content.Parts {
			if part.FunctionCall != nil {
				return v1.ChatStatus_CHAT_STATUS_PENDING_TOOL_USE
			}
		}
	}

	switch reason {
	case genai.FinishReasonStop:
		return v1.ChatStatus_CHAT_STATUS_COMPLETED
	case genai.FinishReasonMaxTokens:
		return v1.ChatStatus_CHAT_STATUS_REACHED_TOKEN_LIMIT
	case genai.FinishReasonSafety,
		genai.FinishReasonBlocklist,
		genai.FinishReasonProhibitedContent,
		genai.FinishReasonSPII,
		genai.FinishReasonImageSafety,
		genai.FinishReasonImageProhibitedContent:
		return v1.ChatStatus_CHAT_STATUS_REFUSED
	default:
		return v1.ChatStatus_CHAT_STATUS_IN_PROGRESS
	}
}

func convertStatisticsFromGoogle(usage *genai.GenerateContentResponseUsageMetadata) *v1.Statistics {
	if usage == nil {
		return nil
	}

	return &v1.Statistics{
		Usage: &v1.Usage{
			InputTokens:       util.ClampUint32(int64(usage.PromptTokenCount)),
			OutputTokens:      util.ClampUint32(int64(usage.CandidatesTokenCount) + int64(usage.ThoughtsTokenCount)),
			CachedInputTokens: util.ClampUint32(int64(usage.CachedContentTokenCount)),
			ReasoningTokens:   util.ClampUint32(int64(usage.ThoughtsTokenCount)),
		},
	}
}

func convertReasoningEffortToGoogleThinkingLevel(effort v1.ReasoningEffort) genai.ThinkingLevel {
	switch effort {
	case v1.ReasoningEffort_REASONING_EFFORT_MINIMAL:
		return genai.ThinkingLevelMinimal
	case v1.ReasoningEffort_REASONING_EFFORT_LOW:
		return genai.ThinkingLevelLow
	case v1.ReasoningEffort_REASONING_EFFORT_MEDIUM:
		return genai.ThinkingLevelMedium
	case v1.ReasoningEffort_REASONING_EFFORT_HIGH,
		v1.ReasoningEffort_REASONING_EFFORT_EXTRA_HIGH,
		v1.ReasoningEffort_REASONING_EFFORT_MAX:
		return genai.ThinkingLevelHigh
	default:
		return genai.ThinkingLevelUnspecified
	}
}
