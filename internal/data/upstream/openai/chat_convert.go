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

package openai

import (
	"strings"

	"github.com/openai/openai-go/v3"
	"github.com/tidwall/gjson"

	v1 "github.com/neuraxes/neurouter/api/neurouter/v1"
	"github.com/neuraxes/neurouter/internal/biz/entity"
	"github.com/neuraxes/neurouter/internal/util"
)

func (r *upstream) convertRequestToOpenAIChat(req *entity.ChatRequest) openai.ChatCompletionNewParams {
	openAIReq := openai.ChatCompletionNewParams{
		Model: req.Model,
	}
	if req.Session != "" {
		openAIReq.PromptCacheKey = openai.Opt(req.Session)
	}
	if req.Config != nil {
		convertGenerationConfigToOpenAIChat(req.Config, &openAIReq)
	}

	for _, message := range req.Messages {
		m := r.convertMessageToOpenAIChat(message)
		openAIReq.Messages = append(openAIReq.Messages, m...)
	}

	if req.Tools != nil {
		var tools []openai.ChatCompletionToolUnionParam
		for _, tool := range req.Tools {
			switch t := tool.Tool.(type) {
			case *v1.Tool_Function_:
				ot := openai.FunctionDefinitionParam{
					Name:       t.Function.Name,
					Parameters: convertSchemaToOpenAIParameters(t.Function.InputSchema),
				}
				if t.Function.Description != "" {
					ot.Description = openai.Opt(t.Function.Description)
				}
				tools = append(tools, openai.ChatCompletionFunctionTool(ot))
			case *v1.Tool_Custom_, *v1.Tool_Builtin_:
				continue
			default:
				r.log.Error("unsupported tool", "tool", t)
			}
		}
		openAIReq.Tools = tools
	}

	return openAIReq
}

func convertGenerationConfigToOpenAIChat(config *v1.GenerationConfig, req *openai.ChatCompletionNewParams) {
	if config == nil {
		return
	}
	if config.MaxTokens != nil {
		req.MaxCompletionTokens = openai.Opt(*config.MaxTokens)
	}
	if config.Temperature != nil {
		req.Temperature = openai.Opt(float64(*config.Temperature))
	}
	if config.TopP != nil {
		req.TopP = openai.Opt(float64(*config.TopP))
	}
	if config.FrequencyPenalty != nil {
		req.FrequencyPenalty = openai.Opt(float64(*config.FrequencyPenalty))
	}
	if config.PresencePenalty != nil {
		req.PresencePenalty = openai.Opt(float64(*config.PresencePenalty))
	}
	if c := config.ReasoningConfig; c != nil && c.Effort > v1.ReasoningEffort_REASONING_EFFORT_UNSPECIFIED {
		req.ReasoningEffort = convertReasoningEffortToOpenAI(c.Effort)
	}
	if len(config.StopSequences) > 0 {
		req.Stop = openai.ChatCompletionNewParamsStopUnion{OfStringArray: config.StopSequences}
	}

	switch g := config.Grammar.(type) {
	case *v1.GenerationConfig_PresetGrammar:
		if g.PresetGrammar == "json_object" {
			req.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{
				OfJSONObject: &openai.ResponseFormatJSONObjectParam{},
			}
		}
	case *v1.GenerationConfig_Schema:
		req.ResponseFormat = openai.ChatCompletionNewParamsResponseFormatUnion{
			OfJSONSchema: &openai.ResponseFormatJSONSchemaParam{
				JSONSchema: openai.ResponseFormatJSONSchemaJSONSchemaParam{
					Name:   "custom_schema",
					Schema: convertSchemaToOpenAIParameters(g.Schema),
				},
			},
		}
	}
}

func (r *upstream) convertMessageToOpenAIChat(message *v1.Message) []openai.ChatCompletionMessageParamUnion {
	plainText, isPlainText := extractOpenAIChatPlainText(message.Contents)

	switch message.Role {
	case v1.Role_ROLE_SYSTEM:
		return r.convertSystemMessageToOpenAIChat(message, plainText, isPlainText)
	case v1.Role_ROLE_USER:
		return r.convertUserMessageToOpenAIChat(message, plainText, isPlainText)
	case v1.Role_ROLE_MODEL:
		return r.convertAssistantMessageToOpenAIChat(message, plainText, isPlainText)
	default:
		r.log.Error("unsupported message role", "role", message.Role)
		return nil
	}
}

func extractOpenAIChatPlainText(contents []*v1.Content) (string, bool) {
	var sb strings.Builder
	isPlainText := true
	for _, content := range contents {
		switch c := content.Content.(type) {
		case *v1.Content_Text:
			if content.IsReasoning() {
				continue
			}
			sb.WriteString(c.Text.GetText())
		case *v1.Content_Image:
			isPlainText = false
		}
	}
	return sb.String(), isPlainText
}

func (r *upstream) convertSystemMessageToOpenAIChat(
	message *v1.Message,
	plainText string,
	isPlainText bool,
) []openai.ChatCompletionMessageParamUnion {
	m := &openai.ChatCompletionSystemMessageParam{}
	if message.Name != "" {
		m.Name = openai.Opt(message.Name)
	}

	switch {
	case isPlainText && r.config.PreferStringContentForSystem:
		m.Content.OfString = openai.Opt(plainText)
	case isPlainText && r.config.PreferSinglePartContent:
		m.Content.OfArrayOfContentParts = append(
			m.Content.OfArrayOfContentParts,
			openai.ChatCompletionContentPartTextParam{Text: plainText},
		)
	default:
		for _, content := range message.Contents {
			switch c := content.GetContent().(type) {
			case *v1.Content_Text:
				m.Content.OfArrayOfContentParts = append(
					m.Content.OfArrayOfContentParts,
					openai.ChatCompletionContentPartTextParam{Text: c.Text.GetText()},
				)
			default:
				r.log.Error("unsupported system content", "content", c)
			}
		}
	}

	return []openai.ChatCompletionMessageParamUnion{{OfSystem: m}}
}

func (r *upstream) convertToolResultToOpenAIChat(
	result *v1.ToolResult,
) (openai.ChatCompletionMessageParamUnion, bool) {
	if result.GetType() == v1.ToolType_TOOL_TYPE_CUSTOM ||
		result.GetType() == v1.ToolType_TOOL_TYPE_BUILTIN {
		return openai.ChatCompletionMessageParamUnion{}, false
	}

	toolMsg := &openai.ChatCompletionToolMessageParam{
		ToolCallID: result.Id,
	}

	outputText := result.GetTextualOutput()
	switch {
	case r.config.PreferStringContentForTool:
		toolMsg.Content.OfString = openai.Opt(outputText)
	case r.config.PreferSinglePartContent:
		toolMsg.Content.OfArrayOfContentParts = append(
			toolMsg.Content.OfArrayOfContentParts,
			openai.ChatCompletionContentPartTextParam{Text: outputText},
		)
	default:
		for _, output := range result.Outputs {
			switch o := output.GetOutput().(type) {
			case *v1.ToolResult_Output_Text:
				toolMsg.Content.OfArrayOfContentParts = append(
					toolMsg.Content.OfArrayOfContentParts,
					openai.ChatCompletionContentPartTextParam{Text: o.Text},
				)
			default:
				r.log.Error("unsupported tool result content", "content", o)
			}
		}
	}

	return openai.ChatCompletionMessageParamUnion{OfTool: toolMsg}, true
}

func (r *upstream) convertUserMessageToOpenAIChat(
	message *v1.Message,
	plainText string,
	isPlainText bool,
) []openai.ChatCompletionMessageParamUnion {
	var result []openai.ChatCompletionMessageParamUnion
	var userContents []*v1.Content

	for _, content := range message.Contents {
		switch c := content.GetContent().(type) {
		case *v1.Content_ToolResult:
			if toolMsg, ok := r.convertToolResultToOpenAIChat(c.ToolResult); ok {
				result = append(result, toolMsg)
			}
		default:
			userContents = append(userContents, content)
		}
	}

	// A message whose contents were all filtered out is dropped rather than sent as an empty user message.
	if len(userContents) == 0 && len(message.Contents) > 0 {
		return result
	}

	m := &openai.ChatCompletionUserMessageParam{}
	if message.Name != "" {
		m.Name = openai.Opt(message.Name)
	}

	switch {
	case isPlainText && r.config.PreferStringContentForUser:
		m.Content.OfString = openai.Opt(plainText)
	case isPlainText && r.config.PreferSinglePartContent:
		m.Content.OfArrayOfContentParts = append(
			m.Content.OfArrayOfContentParts,
			openai.TextContentPart(plainText),
		)
	default:
		for _, content := range userContents {
			switch c := content.GetContent().(type) {
			case *v1.Content_Text:
				m.Content.OfArrayOfContentParts = append(
					m.Content.OfArrayOfContentParts,
					openai.TextContentPart(c.Text.GetText()),
				)
			case *v1.Content_Image:
				m.Content.OfArrayOfContentParts = append(
					m.Content.OfArrayOfContentParts,
					openai.ImageContentPart(
						openai.ChatCompletionContentPartImageImageURLParam{
							URL: convertImageToOpenAIURL(c.Image),
						},
					),
				)
			default:
				r.log.Error("unsupported user content", "content", c)
			}
		}
	}

	return append(result, openai.ChatCompletionMessageParamUnion{OfUser: m})
}

func (r *upstream) convertAssistantMessageToOpenAIChat(
	message *v1.Message,
	plainText string,
	isPlainText bool,
) []openai.ChatCompletionMessageParamUnion {
	m := &openai.ChatCompletionAssistantMessageParam{}
	if message.Name != "" {
		m.Name = openai.Opt(message.Name)
	}

	switch {
	case isPlainText && r.config.PreferStringContentForAssistant:
		m.Content.OfString = openai.Opt(plainText)
	case isPlainText && r.config.PreferSinglePartContent:
		m.Content.OfArrayOfContentParts = append(
			m.Content.OfArrayOfContentParts,
			openai.ChatCompletionAssistantMessageParamContentArrayOfContentPartUnion{
				OfText: &openai.ChatCompletionContentPartTextParam{
					Text: plainText,
				},
			},
		)
	default:
		for _, content := range message.Contents {
			switch c := content.GetContent().(type) {
			case *v1.Content_Text:
				if content.IsReasoning() {
					continue
				}
				m.Content.OfArrayOfContentParts = append(
					m.Content.OfArrayOfContentParts,
					openai.ChatCompletionAssistantMessageParamContentArrayOfContentPartUnion{
						OfText: &openai.ChatCompletionContentPartTextParam{
							Text: c.Text.GetText(),
						},
					},
				)
			case *v1.Content_ToolUse:
				// Tool calls will be processed later
			case *v1.Content_Opaque:
				// Opaque content is not supported by OpenAI
			default:
				r.log.Error("unsupported assistant content", "content", c)
			}
		}
	}

	for _, content := range message.Contents {
		c, ok := content.GetContent().(*v1.Content_ToolUse)
		if !ok {
			continue
		}
		if c.ToolUse.GetType() == v1.ToolType_TOOL_TYPE_CUSTOM ||
			c.ToolUse.GetType() == v1.ToolType_TOOL_TYPE_BUILTIN {
			continue
		}
		m.ToolCalls = append(m.ToolCalls, openai.ChatCompletionMessageToolCallUnionParam{
			OfFunction: &openai.ChatCompletionMessageFunctionToolCallParam{
				ID: c.ToolUse.Id,
				Function: openai.ChatCompletionMessageFunctionToolCallFunctionParam{
					Name:      c.ToolUse.Name,
					Arguments: c.ToolUse.GetTextualInput(),
				},
			},
		})
	}

	// OpenAI rejects an assistant message with neither content nor tool calls, which is what remains
	// when every content is reasoning, opaque, or a custom/builtin tool call.
	if len(message.Contents) > 0 && plainText == "" && len(m.ToolCalls) == 0 {
		return nil
	}

	return []openai.ChatCompletionMessageParamUnion{{OfAssistant: m}}
}

func (r *upstream) convertResponseFromOpenAIChat(
	req *entity.ChatRequest,
	openAIResp *openai.ChatCompletion,
) (resp *entity.ChatResponse) {
	resp = &entity.ChatResponse{
		Id:         req.Id,
		Model:      openAIResp.Model,
		Statistics: convertStatisticsFromOpenAIChat(&openAIResp.Usage),
	}

	if len(openAIResp.Choices) > 0 {
		resp.Status = convertStatusFromOpenAIChat(openAIResp.Choices[0].FinishReason)
		resp.Message = r.convertMessageFromOpenAIChat(&openAIResp.Choices[0].Message)
		resp.Message.Id = openAIResp.ID
	}

	return
}

func (r *upstream) convertMessageFromOpenAIChat(openAIMessage *openai.ChatCompletionMessage) *v1.Message {
	message := &v1.Message{
		Role: v1.Role_ROLE_MODEL,
	}

	if openAIMessage.Content != "" {
		message.Contents = append(message.Contents, &v1.Content{
			Content: v1.NewTextContent(openAIMessage.Content),
		})
	}

	// Support reasoning
	if openAIMessage.JSON.ExtraFields != nil {
		reasoning, ok := openAIMessage.JSON.ExtraFields["reasoning_content"] // DeepSeek
		if !ok {
			reasoning, ok = openAIMessage.JSON.ExtraFields["reasoning"] // OpenRouter
		}
		if ok {
			rc := gjson.Parse(reasoning.Raw()).String()
			if rc != "" {
				message.Contents = append(message.Contents, &v1.Content{
					Phase:   v1.ContentPhase_CONTENT_PHASE_REASONING,
					Content: v1.NewTextContent(rc),
				})
			}
		}
	}

	for _, toolCall := range openAIMessage.ToolCalls {
		// Only function tool calls are supported by OpenAI
		message.Contents = append(message.Contents, &v1.Content{
			Content: &v1.Content_ToolUse{
				ToolUse: &v1.ToolUse{
					Id:   toolCall.ID,
					Name: toolCall.Function.Name,
					Type: v1.ToolType_TOOL_TYPE_FUNCTION,
					Inputs: []*v1.ToolUse_Input{
						{
							Input: &v1.ToolUse_Input_Text{
								Text: toolCall.Function.Arguments,
							},
						},
					},
				},
			},
		})
	}

	return message
}

func (c *openAIChatStreamClient) convertStreamChunkFromOpenAIChat(
	chunk *openai.ChatCompletionChunk,
) []*entity.ChatEvent {
	var events []*entity.ChatEvent

	if !c.messageStarted {
		c.messageStarted = true
		events = append(events, c.newChatEvent(v1.NewMessageStartEvent(chunk.ID, chunk.Model)))
	}

	if len(chunk.Choices) > 0 {
		msg := chunk.Choices[0]

		// Support reasoning content from DeepSeek / OpenRouter
		if msg.Delta.JSON.ExtraFields != nil {
			reasoning, ok := msg.Delta.JSON.ExtraFields["reasoning_content"] // DeepSeek
			if !ok {
				reasoning, ok = msg.Delta.JSON.ExtraFields["reasoning"] // OpenRouter
			}
			if ok {
				rc := gjson.Parse(reasoning.Raw()).String()
				if rc != "" {
					index := c.openTextBlock(&events, v1.ContentPhase_CONTENT_PHASE_REASONING)
					events = append(events, c.newChatEvent(v1.NewContentDeltaTextEvent(index, rc)))
				}
			}
		}

		if msg.Delta.Content != "" {
			index := c.openTextBlock(&events, v1.ContentPhase_CONTENT_PHASE_NORMAL)
			events = append(events, c.newChatEvent(v1.NewContentDeltaTextEvent(index, msg.Delta.Content)))
		}

		for _, toolCall := range msg.Delta.ToolCalls {
			index := c.openToolBlock(&events, toolCall)
			if toolCall.Function.Arguments != "" {
				events = append(
					events,
					c.newChatEvent(v1.NewContentDeltaToolInputTextEvent(index, toolCall.Function.Arguments)),
				)
			}
		}

		if msg.FinishReason != "" {
			c.status = convertStatusFromOpenAIChat(msg.FinishReason)
		}
	}

	if statistics := convertStatisticsFromOpenAIChat(&chunk.Usage); statistics != nil {
		c.closeOpenBlock(&events)
		stop := c.newChatEvent(v1.NewMessageStopEvent(c.status))
		stop.Usage = statistics.Usage
		events = append(events, stop)
		c.stopEmitted = true
	}

	return events
}

// finish emits the closing events when the upstream ends without a usage chunk.
func (c *openAIChatStreamClient) finish() []*entity.ChatEvent {
	if !c.messageStarted || c.stopEmitted {
		return nil
	}

	var events []*entity.ChatEvent
	c.closeOpenBlock(&events)
	events = append(events, c.newChatEvent(v1.NewMessageStopEvent(c.status)))
	c.stopEmitted = true
	return events
}

func (c *openAIChatStreamClient) newChatEvent(event v1.ChatEventPayload) *entity.ChatEvent {
	return v1.NewChatEvent(c.req.GetId(), event)
}

func (c *openAIChatStreamClient) closeOpenBlock(events *[]*entity.ChatEvent) {
	if c.hasOpen {
		*events = append(*events, c.newChatEvent(v1.NewContentStopEvent(c.openIndex)))
		c.hasOpen = false
	}
}

// openTextBlock ensures a streamable text block of the given phase is open,
// closing any previously open block of a different kind, and returns its index.
func (c *openAIChatStreamClient) openTextBlock(events *[]*entity.ChatEvent, phase v1.ContentPhase) uint32 {
	if c.hasOpen && !c.openIsTool && c.openPhase == phase {
		return c.openIndex
	}
	c.closeOpenBlock(events)

	index := c.nextIndex
	c.nextIndex++
	c.hasOpen = true
	c.openIsTool = false
	c.openPhase = phase
	c.openIndex = index
	*events = append(*events, c.newChatEvent(v1.NewContentStartTextEvent(index, phase)))
	return index
}

func (c *openAIChatStreamClient) openToolBlock(
	events *[]*entity.ChatEvent,
	toolCall openai.ChatCompletionChunkChoiceDeltaToolCall,
) uint32 {
	providerIndex := toolCall.Index
	if c.hasOpen && c.openIsTool && c.openToolIndex == providerIndex {
		return c.openIndex
	}
	c.closeOpenBlock(events)

	index := c.nextIndex
	c.nextIndex++
	c.hasOpen = true
	c.openIsTool = true
	c.openIndex = index
	c.openToolIndex = providerIndex
	*events = append(
		*events,
		c.newChatEvent(v1.NewContentStartToolUseEvent(index, toolCall.ID, toolCall.Function.Name)),
	)
	return index
}

func convertStatusFromOpenAIChat(finishReason string) v1.ChatStatus {
	switch finishReason {
	case "stop":
		return v1.ChatStatus_CHAT_STATUS_COMPLETED
	case "length":
		return v1.ChatStatus_CHAT_STATUS_REACHED_TOKEN_LIMIT
	case "tool_calls", "function_call":
		return v1.ChatStatus_CHAT_STATUS_PENDING_TOOL_USE
	case "content_filter":
		return v1.ChatStatus_CHAT_STATUS_REFUSED
	default:
		return v1.ChatStatus_CHAT_STATUS_IN_PROGRESS
	}
}

func convertStatisticsFromOpenAIChat(usage *openai.CompletionUsage) *v1.Statistics {
	if usage == nil ||
		(usage.PromptTokens == 0 &&
			usage.CompletionTokens == 0 &&
			usage.PromptTokensDetails.CachedTokens == 0 &&
			usage.CompletionTokensDetails.ReasoningTokens == 0) {
		return nil
	}

	return &v1.Statistics{
		Usage: &v1.Usage{
			InputTokens:       util.ClampUint32(usage.PromptTokens),
			OutputTokens:      util.ClampUint32(usage.CompletionTokens),
			CachedInputTokens: util.ClampUint32(usage.PromptTokensDetails.CachedTokens),
			ReasoningTokens:   util.ClampUint32(usage.CompletionTokensDetails.ReasoningTokens),
		},
	}
}
