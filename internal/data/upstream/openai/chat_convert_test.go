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
	"log/slog"
	"testing"

	"github.com/openai/openai-go/v3"
	. "github.com/smartystreets/goconvey/convey"

	v1 "github.com/neuraxes/neurouter/api/neurouter/v1"
	"github.com/neuraxes/neurouter/internal/biz/entity"
	"github.com/neuraxes/neurouter/internal/conf"
	"github.com/neuraxes/neurouter/internal/util"
)

func TestConvertMessageToOpenAIChat(t *testing.T) {
	repo := &upstream{
		config: &conf.OpenAIConfig{},
		log:    slog.Default(),
	}

	singlePartTextualMessage := &v1.Message{
		Contents: []*v1.Content{
			{
				Content: v1.NewTextContent("You are helpful assistant."),
			},
		},
	}

	multiPartTextualMessage := &v1.Message{
		Contents: []*v1.Content{
			{
				Content: v1.NewTextContent("You are helpful"),
			},
			{
				Content: v1.NewTextContent(" assistant."),
			},
		},
	}

	multiPartRichMessage := &v1.Message{
		Contents: []*v1.Content{
			{
				Content: v1.NewTextContent("Here is a image:"),
			},
			{
				Content: &v1.Content_Image{
					Image: &v1.Image{
						Source: &v1.Image_Url{
							Url: "https://example.com/image.jpg",
						},
					},
				},
			},
		},
	}

	Convey("Test for SYSTEM role", t, func() {
		repo.config = &conf.OpenAIConfig{}
		singlePartTextualMessage.Role = v1.Role_ROLE_SYSTEM
		multiPartTextualMessage.Role = v1.Role_ROLE_SYSTEM
		multiPartRichMessage.Role = v1.Role_ROLE_SYSTEM

		Convey("with single part textual content", func() {
			params := repo.convertMessageToOpenAIChat(singlePartTextualMessage)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfSystem
			So(result.Content.OfArrayOfContentParts, ShouldHaveLength, 1)
			So(result.Content.OfArrayOfContentParts[0].Text, ShouldEqual, "You are helpful assistant.")
		})

		Convey("with multi part textual content", func() {
			params := repo.convertMessageToOpenAIChat(multiPartTextualMessage)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfSystem
			So(result.Content.OfArrayOfContentParts, ShouldHaveLength, 2)
			So(result.Content.OfArrayOfContentParts[0].Text, ShouldEqual, "You are helpful")
			So(result.Content.OfArrayOfContentParts[1].Text, ShouldEqual, " assistant.")
		})

		Convey("with multi part rich content", func() {
			params := repo.convertMessageToOpenAIChat(multiPartRichMessage)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfSystem
			So(result.Content.OfArrayOfContentParts, ShouldHaveLength, 1)
			So(result.Content.OfArrayOfContentParts[0].Text, ShouldEqual, "Here is a image:")
		})

		Convey("with name", func() {
			message := &v1.Message{
				Role: v1.Role_ROLE_SYSTEM,
				Name: "System",
				Contents: []*v1.Content{
					{
						Content: v1.NewTextContent("Hello"),
					},
				},
			}
			params := repo.convertMessageToOpenAIChat(message)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfSystem
			So(result.Name.Value, ShouldEqual, "System")
		})

		Convey("with PreferStringContentForSystem enabled", func() {
			repo.config = &conf.OpenAIConfig{
				PreferStringContentForSystem: true,
			}

			params := repo.convertMessageToOpenAIChat(multiPartTextualMessage)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfSystem
			So(result.Content.OfString.Value, ShouldEqual, "You are helpful assistant.")
		})

		Convey("with PreferSinglePartContent enabled", func() {
			repo.config = &conf.OpenAIConfig{
				PreferSinglePartContent: true,
			}

			params := repo.convertMessageToOpenAIChat(multiPartTextualMessage)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfSystem
			So(result.Content.OfArrayOfContentParts, ShouldHaveLength, 1)
			So(result.Content.OfArrayOfContentParts[0].Text, ShouldEqual, "You are helpful assistant.")
		})
	})

	Convey("Test for USER role", t, func() {
		repo.config = &conf.OpenAIConfig{}
		singlePartTextualMessage.Role = v1.Role_ROLE_USER
		multiPartTextualMessage.Role = v1.Role_ROLE_USER
		multiPartRichMessage.Role = v1.Role_ROLE_USER

		Convey("with single part textual content", func() {
			params := repo.convertMessageToOpenAIChat(singlePartTextualMessage)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfUser
			So(result.Content.OfArrayOfContentParts, ShouldHaveLength, 1)
			So(result.Content.OfArrayOfContentParts[0].OfText.Text, ShouldEqual, "You are helpful assistant.")
		})

		Convey("with multi part textual content", func() {
			params := repo.convertMessageToOpenAIChat(multiPartTextualMessage)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfUser
			So(result.Content.OfArrayOfContentParts, ShouldHaveLength, 2)
			So(result.Content.OfArrayOfContentParts[0].OfText.Text, ShouldEqual, "You are helpful")
			So(result.Content.OfArrayOfContentParts[1].OfText.Text, ShouldEqual, " assistant.")
		})

		Convey("with multi part rich content", func() {
			params := repo.convertMessageToOpenAIChat(multiPartRichMessage)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfUser
			So(result.Content.OfArrayOfContentParts, ShouldHaveLength, 2)
			So(result.Content.OfArrayOfContentParts[0].OfText.Text, ShouldEqual, "Here is a image:")
			So(
				result.Content.OfArrayOfContentParts[1].OfImageURL.ImageURL.URL,
				ShouldEqual,
				"https://example.com/image.jpg",
			)
		})

		Convey("with name", func() {
			message := &v1.Message{
				Role: v1.Role_ROLE_USER,
				Name: "User",
				Contents: []*v1.Content{
					{
						Content: v1.NewTextContent("Hello"),
					},
				},
			}
			params := repo.convertMessageToOpenAIChat(message)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfUser
			So(result.Name.Value, ShouldEqual, "User")
		})

		Convey("with PreferStringContentForUser enabled", func() {
			repo.config = &conf.OpenAIConfig{
				PreferStringContentForUser: true,
			}

			params := repo.convertMessageToOpenAIChat(multiPartTextualMessage)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfUser
			So(result.Content.OfString.Value, ShouldEqual, "You are helpful assistant.")
		})

		Convey("with PreferSinglePartContent enabled", func() {
			repo.config = &conf.OpenAIConfig{
				PreferSinglePartContent: true,
			}

			params := repo.convertMessageToOpenAIChat(multiPartTextualMessage)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfUser
			So(result.Content.OfArrayOfContentParts, ShouldHaveLength, 1)
			So(result.Content.OfArrayOfContentParts[0].OfText.Text, ShouldEqual, "You are helpful assistant.")
		})

		Convey("with nil Content field", func() {
			message := &v1.Message{
				Role: v1.Role_ROLE_USER,
				Contents: []*v1.Content{
					{
						Content: nil,
					},
				},
			}
			params := repo.convertMessageToOpenAIChat(message)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfUser
			So(result.Content.OfString.Value, ShouldEqual, "")
			So(result.Content.OfArrayOfContentParts, ShouldHaveLength, 0)
		})

		Convey("with empty contents array", func() {
			message := &v1.Message{
				Role:     v1.Role_ROLE_USER,
				Contents: []*v1.Content{},
			}
			params := repo.convertMessageToOpenAIChat(message)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfUser
			So(result.Content.OfString.Value, ShouldEqual, "")
			So(result.Content.OfArrayOfContentParts, ShouldHaveLength, 0)
		})
	})

	Convey("Test for MODEL role", t, func() {
		repo.config = &conf.OpenAIConfig{}
		singlePartTextualMessage.Role = v1.Role_ROLE_MODEL
		multiPartTextualMessage.Role = v1.Role_ROLE_MODEL
		multiPartRichMessage.Role = v1.Role_ROLE_MODEL

		Convey("with single part textual content", func() {
			params := repo.convertMessageToOpenAIChat(singlePartTextualMessage)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfAssistant
			So(result.Content.OfArrayOfContentParts, ShouldHaveLength, 1)
			So(result.Content.OfArrayOfContentParts[0].OfText.Text, ShouldEqual, "You are helpful assistant.")
		})

		Convey("with multi part textual content", func() {
			params := repo.convertMessageToOpenAIChat(multiPartTextualMessage)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfAssistant
			So(result.Content.OfArrayOfContentParts, ShouldHaveLength, 2)
			So(result.Content.OfArrayOfContentParts[0].OfText.Text, ShouldEqual, "You are helpful")
			So(result.Content.OfArrayOfContentParts[1].OfText.Text, ShouldEqual, " assistant.")
		})

		Convey("with multi part rich content", func() {
			params := repo.convertMessageToOpenAIChat(multiPartRichMessage)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfAssistant
			So(result.Content.OfArrayOfContentParts, ShouldHaveLength, 1)
			So(result.Content.OfArrayOfContentParts[0].OfText.Text, ShouldEqual, "Here is a image:")
		})

		Convey("with PreferStringContentForAssistant enabled", func() {
			repo.config = &conf.OpenAIConfig{
				PreferStringContentForAssistant: true,
			}

			params := repo.convertMessageToOpenAIChat(multiPartTextualMessage)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfAssistant
			So(result.Content.OfString.Value, ShouldEqual, "You are helpful assistant.")
		})

		Convey("with PreferSinglePartContent enabled", func() {
			repo.config = &conf.OpenAIConfig{
				PreferSinglePartContent: true,
			}

			params := repo.convertMessageToOpenAIChat(multiPartTextualMessage)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfAssistant
			So(result.Content.OfArrayOfContentParts, ShouldHaveLength, 1)
			So(result.Content.OfArrayOfContentParts[0].OfText.Text, ShouldEqual, "You are helpful assistant.")
		})

		Convey("with name", func() {
			message := &v1.Message{
				Role: v1.Role_ROLE_MODEL,
				Name: "Claude",
				Contents: []*v1.Content{
					{
						Content: v1.NewTextContent("Hello"),
					},
				},
			}
			params := repo.convertMessageToOpenAIChat(message)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfAssistant
			So(result.Name.Value, ShouldEqual, "Claude")
		})

		Convey("with tool calls", func() {
			message := &v1.Message{
				Role: v1.Role_ROLE_MODEL,
				Contents: []*v1.Content{
					{
						Content: v1.NewTextContent("Let me help you"),
					},
					{
						Content: &v1.Content_ToolUse{
							ToolUse: &v1.ToolUse{
								Id:   "call-1",
								Name: "search",
								Inputs: []*v1.ToolUse_Input{
									{
										Input: &v1.ToolUse_Input_Text{
											Text: `{"query":"weather"}`,
										},
									},
								},
							},
						},
					},
					{
						Content: &v1.Content_ToolUse{
							ToolUse: &v1.ToolUse{
								Id:   "call-2",
								Name: "calculate",
								Inputs: []*v1.ToolUse_Input{
									{
										Input: &v1.ToolUse_Input_Text{
											Text: `{"expression":"1+1"}`,
										},
									},
								},
							},
						},
					},
				},
			}
			params := repo.convertMessageToOpenAIChat(message)
			result := params[0].OfAssistant
			calls := result.ToolCalls
			So(calls, ShouldHaveLength, 2)
			So(calls[0].OfFunction.ID, ShouldEqual, "call-1")
			So(calls[0].OfFunction.Function.Name, ShouldEqual, "search")
			So(calls[0].OfFunction.Function.Arguments, ShouldEqual, `{"query":"weather"}`)
			So(calls[1].OfFunction.ID, ShouldEqual, "call-2")
			So(calls[1].OfFunction.Function.Name, ShouldEqual, "calculate")
			So(calls[1].OfFunction.Function.Arguments, ShouldEqual, `{"expression":"1+1"}`)
		})

		Convey("with unsupported tool call type", func() {
			message := &v1.Message{
				Role: v1.Role_ROLE_MODEL,
				Contents: []*v1.Content{
					{
						Content: v1.NewTextContent("Hello"),
					},
				},
			}
			params := repo.convertMessageToOpenAIChat(message)
			result := params[0].OfAssistant
			So(result.ToolCalls, ShouldBeEmpty)
		})

		Convey("with custom and builtin tool calls next to a function call", func() {
			message := &v1.Message{
				Role: v1.Role_ROLE_MODEL,
				Contents: []*v1.Content{
					{
						Content: v1.NewTextContent("Let me help you"),
					},
					{
						Content: &v1.Content_ToolUse{
							ToolUse: &v1.ToolUse{
								Id:     "call-1",
								Name:   "calculate",
								Type:   v1.ToolType_TOOL_TYPE_CUSTOM,
								Inputs: []*v1.ToolUse_Input{{Input: &v1.ToolUse_Input_Text{Text: "1+2"}}},
							},
						},
					},
					{
						Content: &v1.Content_ToolUse{
							ToolUse: &v1.ToolUse{
								Id:   "call-2",
								Name: "web_search",
								Type: v1.ToolType_TOOL_TYPE_BUILTIN,
							},
						},
					},
					{
						Content: &v1.Content_ToolUse{
							ToolUse: &v1.ToolUse{
								Id:   "call-3",
								Name: "search",
								Type: v1.ToolType_TOOL_TYPE_FUNCTION,
								Inputs: []*v1.ToolUse_Input{
									{Input: &v1.ToolUse_Input_Text{Text: `{"query":"weather"}`}},
								},
							},
						},
					},
				},
			}
			params := repo.convertMessageToOpenAIChat(message)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfAssistant
			So(result.Content.OfArrayOfContentParts, ShouldHaveLength, 1)
			So(result.Content.OfArrayOfContentParts[0].OfText.Text, ShouldEqual, "Let me help you")
			So(result.ToolCalls, ShouldHaveLength, 1)
			So(result.ToolCalls[0].OfFunction.ID, ShouldEqual, "call-3")
		})

		Convey("with only custom and builtin tool calls", func() {
			message := &v1.Message{
				Role: v1.Role_ROLE_MODEL,
				Contents: []*v1.Content{
					{
						Content: &v1.Content_ToolUse{
							ToolUse: &v1.ToolUse{
								Id:     "call-1",
								Name:   "calculate",
								Type:   v1.ToolType_TOOL_TYPE_CUSTOM,
								Inputs: []*v1.ToolUse_Input{{Input: &v1.ToolUse_Input_Text{Text: "1+2"}}},
							},
						},
					},
					{
						Content: &v1.Content_ToolUse{
							ToolUse: &v1.ToolUse{
								Id:   "call-2",
								Name: "web_search",
								Type: v1.ToolType_TOOL_TYPE_BUILTIN,
							},
						},
					},
				},
			}
			So(repo.convertMessageToOpenAIChat(message), ShouldBeNil)
		})

		Convey("with only custom tool calls and PreferStringContentForAssistant enabled", func() {
			repo.config = &conf.OpenAIConfig{
				PreferStringContentForAssistant: true,
			}

			message := &v1.Message{
				Role: v1.Role_ROLE_MODEL,
				Contents: []*v1.Content{
					{
						Content: &v1.Content_ToolUse{
							ToolUse: &v1.ToolUse{
								Id:     "call-1",
								Name:   "calculate",
								Type:   v1.ToolType_TOOL_TYPE_CUSTOM,
								Inputs: []*v1.ToolUse_Input{{Input: &v1.ToolUse_Input_Text{Text: "1+2"}}},
							},
						},
					},
				},
			}
			So(repo.convertMessageToOpenAIChat(message), ShouldBeNil)
		})

		Convey("with only reasoning content", func() {
			message := &v1.Message{
				Role: v1.Role_ROLE_MODEL,
				Contents: []*v1.Content{
					{
						Phase:   v1.ContentPhase_CONTENT_PHASE_REASONING,
						Content: v1.NewTextContent("Thinking..."),
					},
				},
			}
			So(repo.convertMessageToOpenAIChat(message), ShouldBeNil)
		})

		Convey("with reasoning content and PreferStringContentForAssistant enabled", func() {
			repo.config = &conf.OpenAIConfig{
				PreferStringContentForAssistant: true,
			}

			message := &v1.Message{
				Role: v1.Role_ROLE_MODEL,
				Contents: []*v1.Content{
					{
						Phase:   v1.ContentPhase_CONTENT_PHASE_REASONING,
						Content: v1.NewTextContent("Thinking..."),
					},
					{
						Content: v1.NewTextContent("Answer"),
					},
				},
			}
			params := repo.convertMessageToOpenAIChat(message)
			So(params, ShouldHaveLength, 1)
			So(params[0].OfAssistant.Content.OfString.Value, ShouldEqual, "Answer")
		})
	})

	Convey("Test for USER role with ToolResult", t, func() {
		repo.config = &conf.OpenAIConfig{}

		Convey("with only tool result", func() {
			message := &v1.Message{
				Role: v1.Role_ROLE_USER,
				Contents: []*v1.Content{
					{
						Content: &v1.Content_ToolResult{
							ToolResult: &v1.ToolResult{
								Id: "tool-call-id-1",
								Outputs: []*v1.ToolResult_Output{
									{
										Output: &v1.ToolResult_Output_Text{
											Text: "Tool execution output 1",
										},
									},
									{
										Output: &v1.ToolResult_Output_Text{
											Text: "Tool execution output 2",
										},
									},
								},
							},
						},
					},
				},
			}
			params := repo.convertMessageToOpenAIChat(message)
			So(params, ShouldHaveLength, 1)
			result := params[0].OfTool
			So(result.ToolCallID, ShouldEqual, "tool-call-id-1")
			So(result.Content.OfArrayOfContentParts, ShouldHaveLength, 2)
			So(result.Content.OfArrayOfContentParts[0].Text, ShouldEqual, "Tool execution output 1")
			So(result.Content.OfArrayOfContentParts[1].Text, ShouldEqual, "Tool execution output 2")
		})

		Convey("with multiple tool results", func() {
			message := &v1.Message{
				Role: v1.Role_ROLE_USER,
				Contents: []*v1.Content{
					{
						Content: &v1.Content_ToolResult{
							ToolResult: &v1.ToolResult{
								Id: "tool-call-id-1",
								Outputs: []*v1.ToolResult_Output{
									{
										Output: &v1.ToolResult_Output_Text{
											Text: "Result 1",
										},
									},
								},
							},
						},
					},
					{
						Content: &v1.Content_ToolResult{
							ToolResult: &v1.ToolResult{
								Id: "tool-call-id-2",
								Outputs: []*v1.ToolResult_Output{
									{
										Output: &v1.ToolResult_Output_Text{
											Text: "Result 2",
										},
									},
								},
							},
						},
					},
				},
			}
			params := repo.convertMessageToOpenAIChat(message)
			So(params, ShouldHaveLength, 2)
			So(params[0].OfTool.ToolCallID, ShouldEqual, "tool-call-id-1")
			So(params[0].OfTool.Content.OfArrayOfContentParts[0].Text, ShouldEqual, "Result 1")
			So(params[1].OfTool.ToolCallID, ShouldEqual, "tool-call-id-2")
			So(params[1].OfTool.Content.OfArrayOfContentParts[0].Text, ShouldEqual, "Result 2")
		})

		Convey("with tool result and user text", func() {
			message := &v1.Message{
				Role: v1.Role_ROLE_USER,
				Contents: []*v1.Content{
					{
						Content: &v1.Content_ToolResult{
							ToolResult: &v1.ToolResult{
								Id: "tool-call-id-1",
								Outputs: []*v1.ToolResult_Output{
									{
										Output: &v1.ToolResult_Output_Text{
											Text: "Tool result",
										},
									},
								},
							},
						},
					},
					{
						Content: v1.NewTextContent("Additional user comment"),
					},
				},
			}
			params := repo.convertMessageToOpenAIChat(message)
			So(params, ShouldHaveLength, 2)
			// First should be tool message
			So(params[0].OfTool.ToolCallID, ShouldEqual, "tool-call-id-1")
			So(params[0].OfTool.Content.OfArrayOfContentParts[0].Text, ShouldEqual, "Tool result")
			// Second should be user message
			So(params[1].OfUser.Content.OfArrayOfContentParts[0].OfText.Text, ShouldEqual, "Additional user comment")
		})

		Convey("with tool result and PreferStringContentForTool enabled", func() {
			repo.config = &conf.OpenAIConfig{
				PreferStringContentForTool: true,
			}

			message := &v1.Message{
				Role: v1.Role_ROLE_USER,
				Contents: []*v1.Content{
					{
						Content: &v1.Content_ToolResult{
							ToolResult: &v1.ToolResult{
								Id: "tool-call-id-1",
								Outputs: []*v1.ToolResult_Output{
									{
										Output: &v1.ToolResult_Output_Text{
											Text: "Result text",
										},
									},
								},
							},
						},
					},
				},
			}
			params := repo.convertMessageToOpenAIChat(message)
			result := params[0].OfTool
			So(result.ToolCallID, ShouldEqual, "tool-call-id-1")
			So(result.Content.OfString.Value, ShouldEqual, "Result text")
		})

		Convey("with a custom tool result and user text", func() {
			message := &v1.Message{
				Role: v1.Role_ROLE_USER,
				Contents: []*v1.Content{
					{
						Content: &v1.Content_ToolResult{
							ToolResult: &v1.ToolResult{
								Id:      "tool-call-id-1",
								Type:    v1.ToolType_TOOL_TYPE_CUSTOM,
								Outputs: []*v1.ToolResult_Output{{Output: &v1.ToolResult_Output_Text{Text: "3"}}},
							},
						},
					},
					{
						Content: v1.NewTextContent("Additional user comment"),
					},
				},
			}
			params := repo.convertMessageToOpenAIChat(message)
			So(params, ShouldHaveLength, 1)
			So(params[0].OfUser.Content.OfArrayOfContentParts[0].OfText.Text, ShouldEqual, "Additional user comment")
		})

		Convey("with only custom and builtin tool results", func() {
			message := &v1.Message{
				Role: v1.Role_ROLE_USER,
				Contents: []*v1.Content{
					{
						Content: &v1.Content_ToolResult{
							ToolResult: &v1.ToolResult{
								Id:      "tool-call-id-1",
								Type:    v1.ToolType_TOOL_TYPE_CUSTOM,
								Outputs: []*v1.ToolResult_Output{{Output: &v1.ToolResult_Output_Text{Text: "3"}}},
							},
						},
					},
					{
						Content: &v1.Content_ToolResult{
							ToolResult: &v1.ToolResult{
								Id:      "tool-call-id-2",
								Type:    v1.ToolType_TOOL_TYPE_BUILTIN,
								Outputs: []*v1.ToolResult_Output{{Output: &v1.ToolResult_Output_Text{Text: "result"}}},
							},
						},
					},
				},
			}
			So(repo.convertMessageToOpenAIChat(message), ShouldBeNil)
		})
	})

	Convey("with unsupported role", t, func() {
		invalidMessage := &v1.Message{
			Role: v1.Role(-1),
			Contents: []*v1.Content{
				{
					Content: v1.NewTextContent("Test"),
				},
			},
		}
		param := repo.convertMessageToOpenAIChat(invalidMessage)
		So(param, ShouldBeNil)
	})
}

func TestConvertRequestToOpenAIChat(t *testing.T) {
	repo := &upstream{
		config: &conf.OpenAIConfig{},
		log:    slog.Default(),
	}

	Convey("Test convertRequestToOpenAIChat", t, func() {
		Convey("with session ID", func() {
			param := repo.convertRequestToOpenAIChat(&entity.ChatRequest{
				Session: "session-1",
				Model:   "gpt-4",
			})

			So(param.PromptCacheKey.Valid(), ShouldBeTrue)
			So(param.PromptCacheKey.Value, ShouldEqual, "session-1")
		})

		Convey("without session ID", func() {
			param := repo.convertRequestToOpenAIChat(&entity.ChatRequest{Model: "gpt-4"})

			So(param.PromptCacheKey.Valid(), ShouldBeFalse)
		})

		Convey("with basic request", func() {
			req := &entity.ChatRequest{
				Model: "gpt-4",
				Messages: []*v1.Message{
					{
						Role: v1.Role_ROLE_USER,
						Contents: []*v1.Content{
							{
								Content: v1.NewTextContent("Hello"),
							},
						},
					},
				},
			}

			param := repo.convertRequestToOpenAIChat(req)
			So(param.Model, ShouldEqual, "gpt-4")
			So(param.Messages, ShouldHaveLength, 1)
			So(param.Tools, ShouldHaveLength, 0)
		})

		Convey("with configuration", func() {
			req := &entity.ChatRequest{
				Model: "gpt-4",
				Config: &v1.GenerationConfig{
					MaxTokens:        new(int64(100)),
					Temperature:      new(float32(0.7)),
					TopP:             new(float32(0.9)),
					FrequencyPenalty: new(float32(1.0)),
					PresencePenalty:  new(float32(1.0)),
					Grammar: &v1.GenerationConfig_PresetGrammar{
						PresetGrammar: "json_object",
					},
				},
			}

			param := repo.convertRequestToOpenAIChat(req)
			So(param.MaxCompletionTokens.Value, ShouldEqual, 100)
			So(param.Temperature.Value, ShouldAlmostEqual, 0.7, 0.000001)
			So(param.TopP.Value, ShouldAlmostEqual, 0.9, 0.000001)
			So(param.FrequencyPenalty.Value, ShouldEqual, 1.0)
			So(param.PresencePenalty.Value, ShouldEqual, 1.0)
			So(param.ResponseFormat.OfJSONObject, ShouldNotBeNil)
		})

		Convey("with schema grammar", func() {
			req := &entity.ChatRequest{
				Model: "gpt-4",
				Config: &v1.GenerationConfig{
					Grammar: &v1.GenerationConfig_Schema{
						Schema: util.MustStructFromMap(map[string]any{
							"type": "object",
							"properties": map[string]any{
								"name": map[string]any{"type": "string"},
							},
							"required": []string{"name"},
						}),
					},
				},
			}

			param := repo.convertRequestToOpenAIChat(req)
			So(param.ResponseFormat.OfJSONSchema, ShouldNotBeNil)
			So(param.ResponseFormat.OfJSONSchema.JSONSchema.Name, ShouldEqual, "custom_schema")
			schemaMap := param.ResponseFormat.OfJSONSchema.JSONSchema.Schema.(openai.FunctionParameters)
			So(schemaMap["type"], ShouldEqual, "object")
			So(schemaMap["properties"], ShouldContainKey, "name")
			So(schemaMap["required"], ShouldResemble, []any{"name"})
		})

		Convey("with gbnf grammar (ignored by OpenAI)", func() {
			req := &entity.ChatRequest{
				Model: "gpt-4",
				Config: &v1.GenerationConfig{
					Grammar: &v1.GenerationConfig_GbnfGrammar{
						GbnfGrammar: `root ::= "hello"`,
					},
				},
			}

			param := repo.convertRequestToOpenAIChat(req)
			So(param.ResponseFormat.OfJSONObject, ShouldBeNil)
			So(param.ResponseFormat.OfJSONSchema, ShouldBeNil)
		})

		Convey("with tools", func() {
			req := &entity.ChatRequest{
				Model: "gpt-4",
				Tools: []*v1.Tool{
					{
						Tool: &v1.Tool_Function_{
							Function: &v1.Tool_Function{
								Name:        "test_function",
								Description: "Test function description",
								InputSchema: util.MustStructFromMap(map[string]any{
									"type": "object",
									"properties": map[string]any{
										"prop1": map[string]any{"type": "string"},
									},
									"required": []string{"prop1"},
								}),
							},
						},
					},
				},
			}

			param := repo.convertRequestToOpenAIChat(req)
			So(param.Tools, ShouldHaveLength, 1)
			fn := param.Tools[0].OfFunction.Function
			So(fn.Name, ShouldEqual, "test_function")
			So(fn.Description.Value, ShouldEqual, "Test function description")
			paramValue := fn.Parameters
			So(paramValue["type"], ShouldEqual, "object")
			So(paramValue["required"], ShouldResemble, []any{"prop1"})
			props := paramValue["properties"].(map[string]any)
			prop1 := props["prop1"].(map[string]any)
			So(prop1["type"], ShouldEqual, "string")
		})

		Convey("with nil config", func() {
			req := &entity.ChatRequest{
				Model:    "gpt-4",
				Messages: []*v1.Message{},
				Config:   nil,
			}

			param := repo.convertRequestToOpenAIChat(req)
			So(param.Model, ShouldEqual, "gpt-4")
			So(param.Temperature.Value, ShouldEqual, 0.0)
			So(param.MaxCompletionTokens.Value, ShouldBeZeroValue)
		})

		Convey("with unsupported tool type", func() {
			req := &entity.ChatRequest{
				Model: "gpt-4",
				Tools: []*v1.Tool{
					{
						Tool: nil,
					},
				},
			}

			param := repo.convertRequestToOpenAIChat(req)
			So(param.Tools, ShouldHaveLength, 0)
		})

		Convey("with custom and builtin tools and their replayed calls", func() {
			req := &entity.ChatRequest{
				Model: "gpt-4",
				Tools: []*v1.Tool{
					{Tool: &v1.Tool_Builtin_{Builtin: &v1.Tool_Builtin{}}},
					{Tool: &v1.Tool_Custom_{Custom: &v1.Tool_Custom{Name: "calculate"}}},
					{Tool: &v1.Tool_Function_{Function: &v1.Tool_Function{Name: "lookup"}}},
				},
				Messages: []*v1.Message{
					{
						Role: v1.Role_ROLE_MODEL,
						Contents: []*v1.Content{{
							Content: &v1.Content_ToolUse{ToolUse: &v1.ToolUse{
								Id:     "custom-1",
								Name:   "calculate",
								Type:   v1.ToolType_TOOL_TYPE_CUSTOM,
								Inputs: []*v1.ToolUse_Input{{Input: &v1.ToolUse_Input_Text{Text: "1+2"}}},
							}},
						}},
					},
					{
						Role: v1.Role_ROLE_USER,
						Contents: []*v1.Content{{
							Content: &v1.Content_ToolResult{ToolResult: &v1.ToolResult{
								Id:      "custom-1",
								Type:    v1.ToolType_TOOL_TYPE_CUSTOM,
								Outputs: []*v1.ToolResult_Output{{Output: &v1.ToolResult_Output_Text{Text: "3"}}},
							}},
						}},
					},
					{
						Role:     v1.Role_ROLE_USER,
						Contents: []*v1.Content{{Content: v1.NewTextContent("Continue")}},
					},
				},
			}

			param := repo.convertRequestToOpenAIChat(req)
			So(param.Tools, ShouldHaveLength, 1)
			So(param.Tools[0].OfFunction.Function.Name, ShouldEqual, "lookup")
			So(param.Messages, ShouldHaveLength, 1)
			So(param.Messages[0].OfUser.Content.OfArrayOfContentParts[0].OfText.Text, ShouldEqual, "Continue")
		})
	})
}

func TestConvertMessageFromOpenAIChat(t *testing.T) {
	repo := &upstream{
		config: &conf.OpenAIConfig{},
		log:    slog.Default(),
	}

	Convey("Test convertMessageFromOpenAIChat", t, func() {
		Convey("with text content", func() {
			openAIMsg := &openai.ChatCompletionMessage{
				Content: " Hello world ",
			}

			msg := repo.convertMessageFromOpenAIChat(openAIMsg)
			So(msg.Id, ShouldBeEmpty)
			So(msg.Role, ShouldEqual, v1.Role_ROLE_MODEL)
			So(msg.Contents[0].GetText().GetText(), ShouldEqual, " Hello world ")
		})

		Convey("with tool calls", func() {
			openAIMsg := &openai.ChatCompletionMessage{
				ToolCalls: []openai.ChatCompletionMessageToolCallUnion{
					{
						ID:   "call-1",
						Type: "function",
						Function: openai.ChatCompletionMessageFunctionToolCallFunction{
							Name:      "test_function",
							Arguments: `{"arg1":"value1"}`,
						},
					},
				},
			}

			msg := repo.convertMessageFromOpenAIChat(openAIMsg)
			So(msg.Id, ShouldBeEmpty)
			So(msg.Role, ShouldEqual, v1.Role_ROLE_MODEL)
			So(msg.Contents, ShouldHaveLength, 1)
			So(msg.Contents[0].GetToolUse().GetId(), ShouldEqual, "call-1")
			So(msg.Contents[0].GetToolUse().GetName(), ShouldEqual, "test_function")
			So(msg.Contents[0].GetToolUse().GetTextualInput(), ShouldEqual, `{"arg1":"value1"}`)
		})

		Convey("with empty content and no tool calls", func() {
			openAIMsg := &openai.ChatCompletionMessage{
				Content:   "",
				ToolCalls: nil,
			}

			msg := repo.convertMessageFromOpenAIChat(openAIMsg)
			So(msg.Id, ShouldBeEmpty)
			So(msg.Role, ShouldEqual, v1.Role_ROLE_MODEL)
			So(msg.Contents, ShouldBeNil)
			// No tool calls, so no Content_ToolUse in Contents
			hasFunctionCall := false
			for _, c := range msg.Contents {
				if _, ok := c.GetContent().(*v1.Content_ToolUse); ok {
					hasFunctionCall = true
				}
			}
			So(hasFunctionCall, ShouldBeFalse)
		})
	})
}

func TestConvertStreamChunkFromOpenAIChat(t *testing.T) {
	Convey("Test convertStreamChunkFromOpenAIChat", t, func() {
		Convey("with content", func() {
			client := &openAIChatStreamClient{}
			chunk := &openai.ChatCompletionChunk{
				ID:    "chatcmpl-1",
				Model: "gpt-4o",
				Choices: []openai.ChatCompletionChunkChoice{
					{
						Delta: openai.ChatCompletionChunkChoiceDelta{
							Content: "Hello",
						},
					},
				},
			}

			events := client.convertStreamChunkFromOpenAIChat(chunk)
			So(len(events), ShouldEqual, 3)
			So(events[0].GetMessageStart(), ShouldNotBeNil)
			So(events[0].GetMessageStart().GetModel(), ShouldEqual, "gpt-4o")
			So(events[1].GetContentStart(), ShouldNotBeNil)
			So(events[1].GetContentStart().Index, ShouldEqual, 0)
			So(events[1].GetContentStart().GetPhase(), ShouldEqual, v1.ContentPhase_CONTENT_PHASE_NORMAL)
			So(events[2].GetContentDelta().Index, ShouldEqual, 0)
			So(events[2].GetContentDelta().GetText(), ShouldEqual, "Hello")
		})

		Convey("with usage statistics", func() {
			client := &openAIChatStreamClient{}
			chunk := &openai.ChatCompletionChunk{
				ID: "msg-1",
				Choices: []openai.ChatCompletionChunkChoice{
					{
						Delta: openai.ChatCompletionChunkChoiceDelta{
							Content: "Hello",
						},
					},
				},
				Usage: openai.CompletionUsage{
					PromptTokens:     5,
					CompletionTokens: 10,
				},
			}

			events := client.convertStreamChunkFromOpenAIChat(chunk)
			last := events[len(events)-1]
			So(last.GetMessageStop(), ShouldNotBeNil)
			So(last.GetUsage().GetInputTokens(), ShouldEqual, 5)
			So(last.GetUsage().GetOutputTokens(), ShouldEqual, 10)
		})

		Convey("with function tool call", func() {
			client := &openAIChatStreamClient{}
			chunk := &openai.ChatCompletionChunk{
				ID: "chatcmpl-1",
				Choices: []openai.ChatCompletionChunkChoice{
					{
						Delta: openai.ChatCompletionChunkChoiceDelta{
							ToolCalls: []openai.ChatCompletionChunkChoiceDeltaToolCall{
								{
									Index: 1,
									ID:    "tool-1",
									Type:  "function",
									Function: openai.ChatCompletionChunkChoiceDeltaToolCallFunction{
										Name:      "my_func",
										Arguments: "{\"foo\":1}",
									},
								},
							},
						},
					},
				},
			}

			events := client.convertStreamChunkFromOpenAIChat(chunk)
			So(len(events), ShouldEqual, 3)
			So(events[1].GetContentStart(), ShouldNotBeNil)
			So(events[1].GetContentStart().GetToolUse().GetId(), ShouldEqual, "tool-1")
			So(events[1].GetContentStart().GetToolUse().GetName(), ShouldEqual, "my_func")
			So(events[2].GetContentDelta().GetToolInputText(), ShouldEqual, "{\"foo\":1}")
		})
	})
}

func TestConvertStatisticsFromOpenAIChat(t *testing.T) {
	Convey("Test convertStatisticsFromOpenAIChat", t, func() {
		Convey("with nil usage", func() {
			result := convertStatisticsFromOpenAIChat(nil)

			Convey("Then the result should be nil", func() {
				So(result, ShouldBeNil)
			})
		})

		Convey("with valid usage statistics", func() {
			usage := &openai.CompletionUsage{
				PromptTokens:     10,
				CompletionTokens: 20,
				PromptTokensDetails: openai.CompletionUsagePromptTokensDetails{
					CachedTokens: 5,
				},
				CompletionTokensDetails: openai.CompletionUsageCompletionTokensDetails{
					ReasoningTokens: 12,
				},
			}

			result := convertStatisticsFromOpenAIChat(usage)

			Convey("Then the converted statistics should have correct values", func() {
				So(result, ShouldNotBeNil)
				So(result.Usage, ShouldNotBeNil)
				So(result.Usage.InputTokens, ShouldEqual, 10)
				So(result.Usage.OutputTokens, ShouldEqual, 20)
				So(result.Usage.CachedInputTokens, ShouldEqual, 5)
				So(result.Usage.ReasoningTokens, ShouldEqual, 12)
			})
		})

		Convey("with zero token counts", func() {
			usage := &openai.CompletionUsage{
				PromptTokens:     0,
				CompletionTokens: 0,
			}

			result := convertStatisticsFromOpenAIChat(usage)

			Convey("Then the converted statistics should be nil", func() {
				So(result, ShouldBeNil)
			})
		})

		Convey("with large token counts", func() {
			usage := &openai.CompletionUsage{
				PromptTokens:     4294967295, // Max uint32
				CompletionTokens: 2147483647, // Large number
				CompletionTokensDetails: openai.CompletionUsageCompletionTokensDetails{
					ReasoningTokens: 1024,
				},
			}

			result := convertStatisticsFromOpenAIChat(usage)

			Convey("Then the converted statistics should handle large values", func() {
				So(result, ShouldNotBeNil)
				So(result.Usage, ShouldNotBeNil)
				So(result.Usage.InputTokens, ShouldEqual, 4294967295)
				So(result.Usage.OutputTokens, ShouldEqual, 2147483647)
				So(result.Usage.ReasoningTokens, ShouldEqual, 1024)
			})
		})

		Convey("with reasoning tokens only", func() {
			usage := &openai.CompletionUsage{
				CompletionTokensDetails: openai.CompletionUsageCompletionTokensDetails{
					ReasoningTokens: 3,
				},
			}

			result := convertStatisticsFromOpenAIChat(usage)

			Convey("Then the converted statistics should include reasoning tokens", func() {
				So(result, ShouldNotBeNil)
				So(result.Usage, ShouldNotBeNil)
				So(result.Usage.ReasoningTokens, ShouldEqual, 3)
			})
		})
	})
}
