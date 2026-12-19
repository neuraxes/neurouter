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
	"log/slog"
	"testing"

	. "github.com/smartystreets/goconvey/convey"
	"google.golang.org/genai"

	v1 "github.com/neuraxes/neurouter/api/neurouter/v1"
	"github.com/neuraxes/neurouter/internal/biz/entity"
	"github.com/neuraxes/neurouter/internal/conf"
	"github.com/neuraxes/neurouter/internal/util"
)

func TestConvertRequestToGoogle(t *testing.T) {
	Convey("Given a request replaying a tool call and its result", t, func() {
		r := &upstream{
			config: &conf.GoogleConfig{},
			log:    slog.Default(),
		}
		req := &entity.ChatRequest{
			Messages: []*v1.Message{
				{
					Role: v1.Role_ROLE_MODEL,
					Contents: []*v1.Content{
						{Content: &v1.Content_ToolUse{ToolUse: &v1.ToolUse{
							Id:     "get_weather:call-1",
							Name:   "get_weather",
							Inputs: []*v1.ToolUse_Input{{Input: &v1.ToolUse_Input_Text{Text: `{"city":"Shanghai"}`}}},
						}}},
					},
				},
				{
					Role: v1.Role_ROLE_USER,
					Contents: []*v1.Content{
						{Content: &v1.Content_ToolResult{ToolResult: &v1.ToolResult{
							Id: "get_weather:call-1",
							Outputs: []*v1.ToolResult_Output{
								{Output: &v1.ToolResult_Output_Text{Text: `{"condition":"cloudy"}`}},
							},
						}}},
					},
				},
			},
		}

		messages, _ := r.convertRequestToGoogle(req)

		Convey("Then the function name and call id are unpacked from the tool ids", func() {
			So(messages, ShouldHaveLength, 2)
			So(messages[0].Parts[0].FunctionCall.ID, ShouldEqual, "call-1")
			response := messages[1].Parts[0].FunctionResponse
			So(response, ShouldNotBeNil)
			So(response.ID, ShouldEqual, "call-1")
			So(response.Name, ShouldEqual, "get_weather")
		})
	})

	Convey("Given a request whose tool ids carry no call id", t, func() {
		r := &upstream{
			config: &conf.GoogleConfig{},
			log:    slog.Default(),
		}
		req := &entity.ChatRequest{
			Messages: []*v1.Message{
				{
					Role: v1.Role_ROLE_MODEL,
					Contents: []*v1.Content{
						{Content: &v1.Content_ToolUse{ToolUse: &v1.ToolUse{
							Id:     "get_weather",
							Name:   "get_weather",
							Inputs: []*v1.ToolUse_Input{{Input: &v1.ToolUse_Input_Text{Text: `{"city":"Shanghai"}`}}},
						}}},
					},
				},
				{
					Role: v1.Role_ROLE_USER,
					Contents: []*v1.Content{
						{Content: &v1.Content_ToolResult{ToolResult: &v1.ToolResult{
							Id: "get_weather",
							Outputs: []*v1.ToolResult_Output{
								{Output: &v1.ToolResult_Output_Text{Text: `{"condition":"cloudy"}`}},
							},
						}}},
					},
				},
			},
		}

		messages, _ := r.convertRequestToGoogle(req)

		Convey("Then both parts are addressed by name alone", func() {
			So(messages, ShouldHaveLength, 2)
			call := messages[0].Parts[0].FunctionCall
			So(call.ID, ShouldBeEmpty)
			So(call.Name, ShouldEqual, "get_weather")
			response := messages[1].Parts[0].FunctionResponse
			So(response.ID, ShouldBeEmpty)
			So(response.Name, ShouldEqual, "get_weather")
		})
	})

	Convey("Given a request replaying a custom tool call and its result", t, func() {
		r := &upstream{
			config: &conf.GoogleConfig{},
			log:    slog.Default(),
		}
		req := &entity.ChatRequest{
			Messages: []*v1.Message{
				{
					Role: v1.Role_ROLE_MODEL,
					Contents: []*v1.Content{
						{Content: &v1.Content_ToolUse{ToolUse: &v1.ToolUse{
							Id:     "call-1",
							Name:   "calculate",
							Type:   v1.ToolType_TOOL_TYPE_CUSTOM,
							Inputs: []*v1.ToolUse_Input{{Input: &v1.ToolUse_Input_Text{Text: "1+2"}}},
						}}},
					},
				},
				{
					Role: v1.Role_ROLE_USER,
					Contents: []*v1.Content{
						{Content: &v1.Content_ToolResult{ToolResult: &v1.ToolResult{
							Id:      "call-1",
							Type:    v1.ToolType_TOOL_TYPE_CUSTOM,
							Outputs: []*v1.ToolResult_Output{{Output: &v1.ToolResult_Output_Text{Text: "3"}}},
						}}},
					},
				},
				{
					Role:     v1.Role_ROLE_USER,
					Contents: []*v1.Content{{Content: v1.NewTextContent("Continue")}},
				},
			},
		}

		messages, _ := r.convertRequestToGoogle(req)

		Convey("Then the messages left without any part are dropped", func() {
			So(messages, ShouldHaveLength, 1)
			So(messages[0].Parts[0].Text, ShouldEqual, "Continue")
		})
	})
}

func TestConvertToolsToGoogle(t *testing.T) {
	Convey("convertToolsToGoogle should convert tools", t, func() {
		tools := []*v1.Tool{
			{
				Tool: &v1.Tool_Function_{
					Function: &v1.Tool_Function{
						Name:        "fn",
						Description: "desc",
						InputSchema: util.MustStructFromMap(map[string]any{
							"type":                 "object",
							"additionalProperties": false,
						}),
					},
				},
			},
		}
		result := convertToolsToGoogle(tools)
		So(result, ShouldHaveLength, 1)
		So(result[0].FunctionDeclarations, ShouldHaveLength, 1)
		So(result[0].FunctionDeclarations[0].Name, ShouldEqual, "fn")
		So(result[0].FunctionDeclarations[0].Description, ShouldEqual, "desc")
		So(result[0].FunctionDeclarations[0].Parameters, ShouldBeNil)
		So(result[0].FunctionDeclarations[0].ParametersJsonSchema, ShouldResemble, map[string]any{
			"type":                 "object",
			"additionalProperties": false,
		})
	})

	Convey("convertToolsToGoogle should return nil for empty input", t, func() {
		So(convertToolsToGoogle(nil), ShouldBeNil)
		So(convertToolsToGoogle([]*v1.Tool{}), ShouldBeNil)
	})

	Convey("convertToolsToGoogle should skip custom tools", t, func() {
		custom := &v1.Tool{Tool: &v1.Tool_Custom_{Custom: &v1.Tool_Custom{Name: "calculate"}}}
		function := &v1.Tool{Tool: &v1.Tool_Function_{Function: &v1.Tool_Function{Name: "lookup"}}}

		result := convertToolsToGoogle([]*v1.Tool{custom, function})
		So(result, ShouldHaveLength, 1)
		So(result[0].FunctionDeclarations, ShouldHaveLength, 1)
		So(result[0].FunctionDeclarations[0].Name, ShouldEqual, "lookup")

		So(convertToolsToGoogle([]*v1.Tool{custom}), ShouldBeNil)
	})
}

func TestConvertSystemInstructionToGoogle(t *testing.T) {
	Convey("Given an upstream with SystemAsUser=true", t, func() {
		r := &upstream{
			config: &conf.GoogleConfig{SystemAsUser: true},
			log:    slog.Default(),
		}
		messages := []*v1.Message{
			{Role: v1.Role_ROLE_SYSTEM, Contents: []*v1.Content{{Content: v1.NewTextContent("sys")}}},
		}
		result := r.convertSystemInstructionToGoogle(messages)
		So(result, ShouldBeNil)
	})

	Convey("Given an upstream with SystemAsUser=false and system messages", t, func() {
		r := &upstream{
			config: &conf.GoogleConfig{SystemAsUser: false},
			log:    slog.Default(),
		}
		messages := []*v1.Message{
			{Role: v1.Role_ROLE_SYSTEM, Contents: []*v1.Content{{Content: v1.NewTextContent("sys prompt")}}},
			{Role: v1.Role_ROLE_USER, Contents: []*v1.Content{{Content: v1.NewTextContent("hi")}}},
		}
		result := r.convertSystemInstructionToGoogle(messages)
		So(result, ShouldNotBeNil)
		So(result.Parts, ShouldHaveLength, 1)
		So(result.Parts[0].Text, ShouldEqual, "sys prompt")
	})

	Convey("Given an upstream with SystemAsUser=false and no system messages", t, func() {
		r := &upstream{
			config: &conf.GoogleConfig{SystemAsUser: false},
			log:    slog.Default(),
		}
		messages := []*v1.Message{
			{Role: v1.Role_ROLE_USER, Contents: []*v1.Content{{Content: v1.NewTextContent("hi")}}},
		}
		result := r.convertSystemInstructionToGoogle(messages)
		So(result, ShouldBeNil)
	})
}

func TestConvertMessageToGoogleContent(t *testing.T) {
	Convey("convertMessageToGoogleContent should convert user message", t, func() {
		msg := &v1.Message{
			Role: v1.Role_ROLE_USER,
			Contents: []*v1.Content{
				{Content: v1.NewTextContent("hi")},
			},
		}
		result := convertMessageToGoogleContent(msg)
		So(result, ShouldNotBeNil)
		So(result.Role, ShouldEqual, "user")
		So(result.Parts, ShouldHaveLength, 1)
		So(result.Parts[0].Text, ShouldEqual, "hi")
	})

	Convey("convertMessageToGoogleContent should convert user message with tool result", t, func() {
		msg := &v1.Message{
			Role: v1.Role_ROLE_USER,
			Contents: []*v1.Content{
				{
					Content: &v1.Content_ToolResult{
						ToolResult: &v1.ToolResult{
							Id: "tool1",
							Outputs: []*v1.ToolResult_Output{
								{
									Output: &v1.ToolResult_Output_Text{
										Text: "result2",
									},
								},
							},
						},
					},
				},
			},
		}
		result := convertMessageToGoogleContent(msg)
		So(result, ShouldNotBeNil)
		So(result.Role, ShouldEqual, "user")
		So(result.Parts, ShouldHaveLength, 1)
		So(result.Parts[0].FunctionResponse, ShouldNotBeNil)
		So(result.Parts[0].FunctionResponse.Name, ShouldEqual, "tool1")
		So(result.Parts[0].FunctionResponse.Response["result"], ShouldEqual, "result2")
	})

	Convey("convertMessageToGoogleContent should handle system role", t, func() {
		msg := &v1.Message{
			Role: v1.Role_ROLE_SYSTEM,
			Contents: []*v1.Content{
				{Content: v1.NewTextContent("sys")},
			},
		}
		result := convertMessageToGoogleContent(msg)
		So(result, ShouldNotBeNil)
		So(result.Role, ShouldEqual, "user")
		So(result.Parts, ShouldHaveLength, 1)
		So(result.Parts[0].Text, ShouldEqual, "sys")
	})

	Convey("convertMessageToGoogleContent should handle model role", t, func() {
		msg := &v1.Message{
			Role: v1.Role_ROLE_MODEL,
			Contents: []*v1.Content{
				{Content: v1.NewTextContent("model")},
			},
		}
		result := convertMessageToGoogleContent(msg)
		So(result, ShouldNotBeNil)
		So(result.Role, ShouldEqual, "model")
		So(result.Parts, ShouldHaveLength, 1)
		So(result.Parts[0].Text, ShouldEqual, "model")
	})

	Convey("convertMessageToGoogleContent should attach the reasoning thought signature", t, func() {
		msg := &v1.Message{
			Role: v1.Role_ROLE_MODEL,
			Contents: []*v1.Content{
				{
					Phase:     v1.ContentPhase_CONTENT_PHASE_REASONING,
					Signature: base64.StdEncoding.EncodeToString([]byte("sig")),
					Content:   v1.NewTextContent("thinking..."),
				},
			},
		}
		result := convertMessageToGoogleContent(msg)
		So(result, ShouldNotBeNil)
		So(result.Parts, ShouldHaveLength, 1)
		So(result.Parts[0].Thought, ShouldBeTrue)
		So(string(result.Parts[0].ThoughtSignature), ShouldEqual, "sig")
	})
}

func TestConvertContentToGooglePart(t *testing.T) {
	Convey("convertContentToGooglePart should convert text", t, func() {
		content := &v1.Content{
			Content: v1.NewTextContent("hello"),
		}
		part := convertContentToGooglePart(content)
		So(part, ShouldNotBeNil)
		So(part.Text, ShouldEqual, "hello")
	})

	Convey("convertContentToGooglePart should convert image data", t, func() {
		content := &v1.Content{
			Content: &v1.Content_Image{
				Image: &v1.Image{
					Source: &v1.Image_Data{
						Data: []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A},
					},
				},
			},
		}
		part := convertContentToGooglePart(content)
		So(part, ShouldNotBeNil)
		So(part.InlineData, ShouldNotBeNil)
		So(part.InlineData.MIMEType, ShouldEqual, "image/png")
	})

	Convey("convertContentToGooglePart should convert image data with explicit mime type", t, func() {
		content := &v1.Content{
			Content: &v1.Content_Image{
				Image: &v1.Image{
					MimeType: "image/jpeg",
					Source: &v1.Image_Data{
						Data: []byte{0xFF, 0xD8, 0xFF},
					},
				},
			},
		}
		part := convertContentToGooglePart(content)
		So(part, ShouldNotBeNil)
		So(part.InlineData, ShouldNotBeNil)
		So(part.InlineData.MIMEType, ShouldEqual, "image/jpeg")
	})

	Convey("convertContentToGooglePart should convert image base64 with explicit mime type", t, func() {
		content := &v1.Content{
			Content: &v1.Content_Image{
				Image: &v1.Image{
					MimeType: "image/png",
					Source: &v1.Image_Base64{
						Base64: "aGVsbG8=",
					},
				},
			},
		}
		part := convertContentToGooglePart(content)
		So(part, ShouldNotBeNil)
		So(part.InlineData, ShouldNotBeNil)
		So(part.InlineData.MIMEType, ShouldEqual, "image/png")
		So(string(part.InlineData.Data), ShouldEqual, "hello")
	})

	Convey("convertContentToGooglePart should convert image URL", t, func() {
		content := &v1.Content{
			Content: &v1.Content_Image{
				Image: &v1.Image{
					MimeType: "image/png",
					Source: &v1.Image_Url{
						Url: "https://example.com/image.png",
					},
				},
			},
		}
		part := convertContentToGooglePart(content)
		So(part, ShouldNotBeNil)
		So(part.FileData, ShouldNotBeNil)
		So(part.FileData.FileURI, ShouldEqual, "https://example.com/image.png")
		So(part.FileData.MIMEType, ShouldEqual, "image/png")
	})

	Convey("convertContentToGooglePart should convert tool call with valid JSON", t, func() {
		args := map[string]any{"foo": "bar"}
		argsJSON, _ := json.Marshal(args)
		content := &v1.Content{
			Content: &v1.Content_ToolUse{
				ToolUse: &v1.ToolUse{
					Id:   "fn:call-1",
					Name: "fn",
					Inputs: []*v1.ToolUse_Input{
						{
							Input: &v1.ToolUse_Input_Text{
								Text: string(argsJSON),
							},
						},
					},
				},
			},
		}
		part := convertContentToGooglePart(content)
		So(part, ShouldNotBeNil)
		So(part.FunctionCall, ShouldNotBeNil)
		So(part.FunctionCall.ID, ShouldEqual, "call-1")
		So(part.FunctionCall.Name, ShouldEqual, "fn")
		So(part.FunctionCall.Args, ShouldResemble, args)
	})

	Convey("convertContentToGooglePart should convert tool call with invalid JSON", t, func() {
		content := &v1.Content{
			Content: &v1.Content_ToolUse{
				ToolUse: &v1.ToolUse{
					Name: "fn",
					Inputs: []*v1.ToolUse_Input{
						{
							Input: &v1.ToolUse_Input_Text{
								Text: "invalid json",
							},
						},
					},
				},
			},
		}
		part := convertContentToGooglePart(content)
		So(part, ShouldNotBeNil)
		So(part.FunctionCall, ShouldNotBeNil)
		So(part.FunctionCall.Name, ShouldEqual, "fn")
		So(part.FunctionCall.Args, ShouldResemble, map[string]any{"args": "invalid json"})
	})

	Convey("convertContentToGooglePart should convert tool result with valid JSON", t, func() {
		output := map[string]any{"status": "success"}
		outputJSON, _ := json.Marshal(output)
		content := &v1.Content{
			Content: &v1.Content_ToolResult{
				ToolResult: &v1.ToolResult{
					Id: "fn:tool-id",
					Outputs: []*v1.ToolResult_Output{
						{
							Output: &v1.ToolResult_Output_Text{
								Text: string(outputJSON),
							},
						},
					},
				},
			},
		}
		part := convertContentToGooglePart(content)
		So(part, ShouldNotBeNil)
		So(part.FunctionResponse, ShouldNotBeNil)
		So(part.FunctionResponse.ID, ShouldEqual, "tool-id")
		So(part.FunctionResponse.Name, ShouldEqual, "fn")
		So(part.FunctionResponse.Response, ShouldResemble, output)
	})

	Convey("convertContentToGooglePart should convert tool result with plain text", t, func() {
		content := &v1.Content{
			Content: &v1.Content_ToolResult{
				ToolResult: &v1.ToolResult{
					Id: "tool-id",
					Outputs: []*v1.ToolResult_Output{
						{
							Output: &v1.ToolResult_Output_Text{
								Text: "result text",
							},
						},
					},
				},
			},
		}
		part := convertContentToGooglePart(content)
		So(part, ShouldNotBeNil)
		So(part.FunctionResponse, ShouldNotBeNil)
		So(part.FunctionResponse.Name, ShouldEqual, "tool-id")
		So(part.FunctionResponse.Response, ShouldResemble, map[string]any{"result": "result text"})
	})

	Convey("convertContentToGooglePart should convert tool result with image output", t, func() {
		content := &v1.Content{
			Content: &v1.Content_ToolResult{
				ToolResult: &v1.ToolResult{
					Id: "tool-id",
					Outputs: []*v1.ToolResult_Output{
						{
							Output: &v1.ToolResult_Output_Text{
								Text: `{"status":"ok"}`,
							},
						},
						{
							Output: &v1.ToolResult_Output_Image{
								Image: &v1.Image{
									MimeType: "image/png",
									Source: &v1.Image_Data{
										Data: []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A},
									},
								},
							},
						},
					},
				},
			},
		}
		part := convertContentToGooglePart(content)
		So(part, ShouldNotBeNil)
		So(part.FunctionResponse, ShouldNotBeNil)
		So(part.FunctionResponse.Name, ShouldEqual, "tool-id")
		So(part.FunctionResponse.Response, ShouldResemble, map[string]any{"status": "ok"})
		So(part.FunctionResponse.Parts, ShouldHaveLength, 1)
		So(part.FunctionResponse.Parts[0].InlineData, ShouldNotBeNil)
		So(part.FunctionResponse.Parts[0].InlineData.MIMEType, ShouldEqual, "image/png")
	})

	Convey("convertContentToGooglePart should drop reasoning content without a signature", t, func() {
		content := &v1.Content{
			Phase:   v1.ContentPhase_CONTENT_PHASE_REASONING,
			Content: v1.NewTextContent("thinking..."),
		}
		So(convertContentToGooglePart(content), ShouldBeNil)
	})

	Convey("convertContentToGooglePart should replay reasoning content carrying a signature", t, func() {
		content := &v1.Content{
			Phase:     v1.ContentPhase_CONTENT_PHASE_REASONING,
			Signature: base64.StdEncoding.EncodeToString([]byte("sig")),
			Content:   v1.NewTextContent("thinking..."),
		}
		part := convertContentToGooglePart(content)
		So(part, ShouldNotBeNil)
		So(part.Thought, ShouldBeTrue)
		So(part.Text, ShouldEqual, "thinking...")
	})

	Convey("convertContentToGooglePart should return nil for unknown", t, func() {
		content := &v1.Content{}
		So(convertContentToGooglePart(content), ShouldBeNil)
	})

	Convey("convertContentToGooglePart should return nil for unknown image source", t, func() {
		content := &v1.Content{
			Content: &v1.Content_Image{
				Image: &v1.Image{
					Source: nil, // triggers default case
				},
			},
		}
		So(convertContentToGooglePart(content), ShouldBeNil)
	})
}

func TestConvertMessageFromGoogleContent(t *testing.T) {
	Convey("convertMessageFromGoogleContent should convert text", t, func() {
		content := &genai.Content{
			Parts: []*genai.Part{{Text: "hello"}},
			Role:  "model",
		}
		msg := convertMessageFromGoogleContent(content)
		So(msg, ShouldNotBeNil)
		So(msg.Role, ShouldEqual, v1.Role_ROLE_MODEL)
		So(msg.Contents, ShouldHaveLength, 1)
		So(msg.Contents[0].GetText().GetText(), ShouldEqual, "hello")
	})

	Convey("convertMessageFromGoogleContent should convert reasoning (thought)", t, func() {
		content := &genai.Content{
			Parts: []*genai.Part{{Text: "thinking...", Thought: true}},
			Role:  "model",
		}
		msg := convertMessageFromGoogleContent(content)
		So(msg, ShouldNotBeNil)
		So(msg.Role, ShouldEqual, v1.Role_ROLE_MODEL)
		So(msg.Contents, ShouldHaveLength, 1)
		So(msg.Contents[0].GetPhase(), ShouldEqual, v1.ContentPhase_CONTENT_PHASE_REASONING)
		So(msg.Contents[0].GetText().GetText(), ShouldEqual, "thinking...")
	})

	Convey("convertMessageFromGoogleContent should skip thought without text", t, func() {
		content := &genai.Content{
			Parts: []*genai.Part{{Thought: true}},
			Role:  "model",
		}
		msg := convertMessageFromGoogleContent(content)
		So(msg, ShouldNotBeNil)
		So(msg.Contents, ShouldBeEmpty)
	})

	Convey("convertMessageFromGoogleContent should convert function call", t, func() {
		part := &genai.FunctionCall{
			Name: "fn",
			Args: map[string]any{"foo": "bar"},
		}
		content := &genai.Content{
			Parts: []*genai.Part{{FunctionCall: part}},
			Role:  "model",
		}
		msg := convertMessageFromGoogleContent(content)
		So(msg, ShouldNotBeNil)
		So(msg.Contents, ShouldHaveLength, 1)
		So(msg.Contents[0].GetToolUse().GetId(), ShouldEqual, "fn")
		So(msg.Contents[0].GetToolUse().GetName(), ShouldEqual, "fn")
		So(msg.Contents[0].GetToolUse().GetTextualInput(), ShouldEqual, `{"foo":"bar"}`)
	})

	Convey("convertMessageFromGoogleContent should pack an assigned call id behind the function name", t, func() {
		content := &genai.Content{
			Parts: []*genai.Part{{FunctionCall: &genai.FunctionCall{
				ID:   "call-1",
				Name: "fn",
				Args: map[string]any{"foo": "bar"},
			}}},
			Role: "model",
		}
		msg := convertMessageFromGoogleContent(content)
		So(msg, ShouldNotBeNil)
		So(msg.Contents, ShouldHaveLength, 1)
		So(msg.Contents[0].GetToolUse().GetId(), ShouldEqual, "fn:call-1")
		So(msg.Contents[0].GetToolUse().GetName(), ShouldEqual, "fn")
	})

	Convey("convertMessageFromGoogleContent should skip function call with marshal error", t, func() {
		// Use a value that cannot be marshaled to JSON (e.g., a channel)
		part := &genai.FunctionCall{
			Name: "fn",
			Args: map[string]any{"bad": make(chan int)},
		}
		content := &genai.Content{
			Parts: []*genai.Part{{FunctionCall: part}},
			Role:  "model",
		}
		msg := convertMessageFromGoogleContent(content)
		So(msg, ShouldNotBeNil)
		So(msg.Contents, ShouldBeEmpty)
	})
}

func TestConvertStatusFromGoogle(t *testing.T) {
	Convey("Given various Google finish reasons without function calls", t, func() {
		So(convertStatusFromGoogle(genai.FinishReasonStop, nil), ShouldEqual, v1.ChatStatus_CHAT_STATUS_COMPLETED)
		So(
			convertStatusFromGoogle(genai.FinishReasonMaxTokens, nil),
			ShouldEqual,
			v1.ChatStatus_CHAT_STATUS_REACHED_TOKEN_LIMIT,
		)
		So(convertStatusFromGoogle(genai.FinishReasonSafety, nil), ShouldEqual, v1.ChatStatus_CHAT_STATUS_REFUSED)
		So(convertStatusFromGoogle(genai.FinishReasonBlocklist, nil), ShouldEqual, v1.ChatStatus_CHAT_STATUS_REFUSED)
		So(
			convertStatusFromGoogle(genai.FinishReasonProhibitedContent, nil),
			ShouldEqual,
			v1.ChatStatus_CHAT_STATUS_REFUSED,
		)
		So(convertStatusFromGoogle(genai.FinishReasonSPII, nil), ShouldEqual, v1.ChatStatus_CHAT_STATUS_REFUSED)
		So(
			convertStatusFromGoogle(genai.FinishReasonRecitation, nil),
			ShouldEqual,
			v1.ChatStatus_CHAT_STATUS_IN_PROGRESS,
		)
		So(
			convertStatusFromGoogle(genai.FinishReasonUnspecified, nil),
			ShouldEqual,
			v1.ChatStatus_CHAT_STATUS_IN_PROGRESS,
		)
		So(convertStatusFromGoogle(genai.FinishReason(""), nil), ShouldEqual, v1.ChatStatus_CHAT_STATUS_IN_PROGRESS)
		So(
			convertStatusFromGoogle(genai.FinishReason("unknown"), nil),
			ShouldEqual,
			v1.ChatStatus_CHAT_STATUS_IN_PROGRESS,
		)
	})

	Convey("Given STOP finish reason with function call in content", t, func() {
		content := &genai.Content{
			Parts: []*genai.Part{
				{
					FunctionCall: &genai.FunctionCall{
						Name: "get_weather",
						Args: map[string]any{"city": "Shanghai"},
					},
				},
			},
		}
		So(
			convertStatusFromGoogle(genai.FinishReasonStop, content),
			ShouldEqual,
			v1.ChatStatus_CHAT_STATUS_PENDING_TOOL_USE,
		)
	})

	Convey("Given STOP finish reason with text content only", t, func() {
		content := &genai.Content{
			Parts: []*genai.Part{
				{Text: "Hello world"},
			},
		}
		So(convertStatusFromGoogle(genai.FinishReasonStop, content), ShouldEqual, v1.ChatStatus_CHAT_STATUS_COMPLETED)
	})

	Convey("Given STOP finish reason with mixed content including function call", t, func() {
		content := &genai.Content{
			Parts: []*genai.Part{
				{Text: "Let me check the weather for you."},
				{
					FunctionCall: &genai.FunctionCall{
						Name: "get_weather",
						Args: map[string]any{"city": "Beijing"},
					},
				},
			},
		}
		So(
			convertStatusFromGoogle(genai.FinishReasonStop, content),
			ShouldEqual,
			v1.ChatStatus_CHAT_STATUS_PENDING_TOOL_USE,
		)
	})
}

func TestConvertStatisticsFromGoogle(t *testing.T) {
	Convey("convertStatisticsFromGoogle should convert usage metadata", t, func() {
		usage := &genai.GenerateContentResponseUsageMetadata{
			PromptTokenCount:        100,
			CandidatesTokenCount:    50,
			ThoughtsTokenCount:      30,
			CachedContentTokenCount: 25,
		}

		stats := convertStatisticsFromGoogle(usage)

		So(stats, ShouldNotBeNil)
		So(stats.Usage, ShouldNotBeNil)
		So(stats.Usage.InputTokens, ShouldEqual, 100)
		So(stats.Usage.OutputTokens, ShouldEqual, 80)
		So(stats.Usage.CachedInputTokens, ShouldEqual, 25)
		So(stats.Usage.ReasoningTokens, ShouldEqual, 30)
	})

	Convey("convertStatisticsFromGoogle should return nil for nil input", t, func() {
		stats := convertStatisticsFromGoogle(nil)
		So(stats, ShouldBeNil)
	})

	Convey("convertStatisticsFromGoogle should handle zero values", t, func() {
		usage := &genai.GenerateContentResponseUsageMetadata{
			PromptTokenCount:        0,
			CandidatesTokenCount:    0,
			CachedContentTokenCount: 0,
		}

		stats := convertStatisticsFromGoogle(usage)

		So(stats, ShouldNotBeNil)
		So(stats.Usage, ShouldNotBeNil)
		So(stats.Usage.InputTokens, ShouldEqual, 0)
		So(stats.Usage.OutputTokens, ShouldEqual, 0)
		So(stats.Usage.CachedInputTokens, ShouldEqual, 0)
		So(stats.Usage.ReasoningTokens, ShouldEqual, 0)
	})
}
