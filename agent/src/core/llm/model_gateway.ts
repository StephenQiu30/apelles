import {createOpenAICompatible} from '@ai-sdk/openai-compatible';
import type {StreamFn} from '@earendil-works/pi-agent-core';
import type {
  Api,
  AssistantMessage,
  Message,
  Model,
  ThinkingContent,
  ToolCall,
} from '@earendil-works/pi-ai';
import {createAssistantMessageEventStream} from '@earendil-works/pi-ai/utils/event-stream';
import {contentText} from '@earendil-works/pi-ai/utils/text';
import {
  getCurrentSystemPrompt,
  getCurrentTools,
} from '@earendil-works/pi-ai/utils/transcript';
import {Logger} from '@nestjs/common';
import {createGateway, jsonSchema, streamText, tool} from 'ai';
import type {
  AssistantContent,
  LanguageModelUsage,
  ModelMessage,
  ProviderMetadata,
} from 'ai';
import {z} from 'zod';

const logger = new Logger('ModelGateway');
const defaultContextWindow = 128_000;
const defaultMaxOutputTokens = 4096;

export interface GatewayConfig {
  apiKey: string;
  modelId: string;
  baseUrl?: string;
  contextWindow?: number;
  maxOutputTokens?: number;
  reasoning?: boolean;
}

export interface ModelAttemptRecord {
  modelId: string;
  provider: string;
  responseId?: string;
  stopReason: AssistantMessage['stopReason'];
  durationMs: number;
  usageKnown: boolean;
  inputTokens?: number;
  outputTokens?: number;
  cacheReadTokens?: number;
  cacheWriteTokens?: number;
  reasoningTokens?: number;
  totalTokens?: number;
  errorCode?: string;
}

export interface ModelGatewayOptions {
  onAttempt?: (record: ModelAttemptRecord) => void;
}

export interface ModelGateway {
  model: Model<Api>;
  streamFn: StreamFn;
}

const toolArguments = z.record(z.string(), z.json());
const providerMetadataSchema = z.record(
  z.string(),
  z.record(z.string(), z.json()),
);

function serializeProviderMetadata(
  metadata: ProviderMetadata | undefined,
): string | undefined {
  if (!metadata || Object.keys(metadata).length === 0) {
    return undefined;
  }
  return JSON.stringify(metadata);
}

function parseProviderMetadata(
  signature: string | undefined,
): ProviderMetadata | undefined {
  if (!signature) {
    return undefined;
  }
  try {
    const parsed = providerMetadataSchema.safeParse(JSON.parse(signature));
    return parsed.success
      ? (parsed.data as unknown as ProviderMetadata)
      : undefined;
  } catch {
    return undefined;
  }
}

function classifyGatewayError(error: unknown, aborted: boolean): string {
  if (aborted) {
    return 'aborted';
  }
  if (error instanceof DOMException && error.name === 'TimeoutError') {
    return 'timeout';
  }
  if (error instanceof Error) {
    if (error.message === 'Invalid model tool call') {
      return 'invalid_tool_call';
    }
    if (error.message === 'Inconsistent model tool calls') {
      return 'inconsistent_tool_calls';
    }
    if (error.message === 'Incomplete model response') {
      return 'incomplete_response';
    }
    if ('statusCode' in error && typeof error.statusCode === 'number') {
      if (error.statusCode === 429) {
        return 'rate_limited';
      }
      if (error.statusCode === 401 || error.statusCode === 403) {
        return 'upstream_auth_failed';
      }
      if (error.statusCode >= 500) {
        return 'upstream_server_error';
      }
      return `upstream_http_${error.statusCode}`;
    }
  }
  return 'upstream_error';
}

function toModelMessages(messages: Message[]): ModelMessage[] {
  const result: ModelMessage[] = [];
  for (const message of messages) {
    switch (message.role) {
      case 'system':
        break; // Pi resolves the full system prompt separately.
      case 'user':
        result.push({role: 'user', content: contentText(message.content)});
        break;
      case 'assistant': {
        const content: AssistantContent = [];
        for (const part of message.content) {
          if (part.type === 'text') {
            content.push({type: 'text', text: part.text});
          } else if (part.type === 'thinking') {
            // Preserve in-memory reasoning & opaque signatures across turns of the same run.
            const providerOptions = parseProviderMetadata(
              part.thinkingSignature,
            );
            content.push({
              type: 'reasoning',
              text: part.thinking,
              ...(providerOptions ? {providerOptions} : {}),
            });
          } else if (part.type === 'toolCall') {
            content.push({
              type: 'tool-call',
              toolCallId: part.id,
              toolName: part.name,
              input: part.arguments,
            });
          }
        }
        result.push({role: 'assistant', content});
        break;
      }
      case 'toolResult':
        result.push({
          role: 'tool',
          content: [
            {
              type: 'tool-result',
              toolCallId: message.toolCallId,
              toolName: message.toolName,
              output: {
                type: message.isError ? 'error-text' : 'text',
                value: contentText(message.content),
              },
            },
          ],
        });
        break;
    }
  }
  return result;
}

function applyUsage(
  message: AssistantMessage,
  usage: LanguageModelUsage | undefined,
): {
  usageKnown: boolean;
  inputTokens?: number;
  outputTokens?: number;
  cacheReadTokens?: number;
  cacheWriteTokens?: number;
  reasoningTokens?: number;
  totalTokens?: number;
} {
  const usageKnown =
    typeof usage?.inputTokens === 'number' &&
    typeof usage?.outputTokens === 'number';
  const cacheRead = usage?.inputTokenDetails?.cacheReadTokens ?? 0;
  const cacheWrite = usage?.inputTokenDetails?.cacheWriteTokens ?? 0;
  const reasoningTokens = usage?.outputTokenDetails?.reasoningTokens;
  const inputTokens = usageKnown
    ? Math.max(0, (usage.inputTokens ?? 0) - cacheRead - cacheWrite)
    : 0;
  const outputTokens = usageKnown ? (usage.outputTokens ?? 0) : 0;
  const totalTokens = usageKnown
    ? (usage.totalTokens ??
      (usage.inputTokens ?? 0) + (usage.outputTokens ?? 0))
    : 0;
  message.usage = {
    ...message.usage,
    cacheRead,
    cacheWrite,
    input: inputTokens,
    output: outputTokens,
    totalTokens,
    ...(typeof reasoningTokens === 'number'
      ? {reasoning: reasoningTokens}
      : {}),
  };
  return usageKnown
    ? {
        usageKnown: true,
        inputTokens,
        outputTokens,
        cacheReadTokens: cacheRead,
        cacheWriteTokens: cacheWrite,
        ...(typeof reasoningTokens === 'number' ? {reasoningTokens} : {}),
        totalTokens,
      }
    : {usageKnown: false};
}

/** Makes one streaming model request per Pi turn. Only Pi executes tools. */
export function createModelGateway(
  config: GatewayConfig,
  gatewayOptions: ModelGatewayOptions = {},
): ModelGateway {
  const provider = config.baseUrl
    ? createOpenAICompatible({
        name: 'apelles',
        baseURL: config.baseUrl,
        apiKey: config.apiKey,
      })
    : createGateway({apiKey: config.apiKey});
  const languageModel = provider(config.modelId);
  const model: Model<Api> = {
    api: 'vercel-ai-sdk',
    provider: languageModel.provider,
    id: config.modelId,
    name: config.modelId,
    baseUrl: config.baseUrl ?? '',
    input: ['text'],
    reasoning: config.reasoning ?? false,
    // Local execution limits. Pricing and settlement belong to the Go service.
    contextWindow: config.contextWindow ?? defaultContextWindow,
    maxTokens: config.maxOutputTokens ?? defaultMaxOutputTokens,
    cost: {input: 0, output: 0, cacheRead: 0, cacheWrite: 0},
  };

  const streamFn: StreamFn = (currentModel, context, options) => {
    const startedAt = performance.now();
    const stream = createAssistantMessageEventStream();
    const message: AssistantMessage = {
      role: 'assistant',
      api: currentModel.api,
      provider: currentModel.provider,
      model: currentModel.id,
      timestamp: Date.now(),
      stopReason: 'stop',
      content: [],
      usage: {
        input: 0,
        output: 0,
        cacheRead: 0,
        cacheWrite: 0,
        totalTokens: 0,
        cost: {input: 0, output: 0, cacheRead: 0, cacheWrite: 0, total: 0},
      },
    };

    const run = async () => {
      stream.push({type: 'start', partial: {...message, content: []}});
      try {
        const tools = Object.fromEntries(
          getCurrentTools(context.messages).map(
            ({name, description, parameters}) => [
              name,
              tool({description, inputSchema: jsonSchema(parameters)}),
            ],
          ),
        );
        const result = streamText({
          model: languageModel,
          system: getCurrentSystemPrompt(context.messages),
          messages: toModelMessages(context.messages),
          tools,
          maxRetries: 0,
          maxOutputTokens: currentModel.maxTokens,
          abortSignal: options?.signal,
          // Errors are handled and logged without leaking upstream bodies via fullStream.
          onError: () => {},
        });

        const textIndexes = new Map<string, number>();
        const reasoningIndexes = new Map<string, number>();
        const toolIndexes = new Map<string, number>();
        let finishReason: string | undefined;
        let stepUsage: LanguageModelUsage | undefined;
        let responseId: string | undefined;

        for await (const part of result.fullStream) {
          switch (part.type) {
            case 'text-start': {
              const index = message.content.length;
              message.content.push({type: 'text', text: ''});
              textIndexes.set(part.id, index);
              stream.push({
                type: 'text_start',
                contentIndex: index,
                partial: message,
              });
              break;
            }
            case 'text-delta': {
              let index = textIndexes.get(part.id);
              if (index === undefined) {
                index = message.content.length;
                message.content.push({type: 'text', text: ''});
                textIndexes.set(part.id, index);
                stream.push({
                  type: 'text_start',
                  contentIndex: index,
                  partial: message,
                });
              }
              const block = message.content[index];
              if (block?.type === 'text') {
                block.text += part.text;
              }
              stream.push({
                type: 'text_delta',
                contentIndex: index,
                delta: part.text,
                partial: message,
              });
              break;
            }
            case 'text-end': {
              const index = textIndexes.get(part.id);
              if (index !== undefined) {
                const block = message.content[index];
                stream.push({
                  type: 'text_end',
                  contentIndex: index,
                  content: block?.type === 'text' ? block.text : '',
                  partial: message,
                });
              }
              break;
            }
            case 'reasoning-start': {
              const index = message.content.length;
              const block: ThinkingContent = {
                type: 'thinking',
                thinking: '',
                ...(part.providerMetadata
                  ? {
                      thinkingSignature: serializeProviderMetadata(
                        part.providerMetadata,
                      ),
                    }
                  : {}),
              };
              message.content.push(block);
              reasoningIndexes.set(part.id, index);
              stream.push({
                type: 'thinking_start',
                contentIndex: index,
                partial: message,
              });
              break;
            }
            case 'reasoning-delta': {
              let index = reasoningIndexes.get(part.id);
              if (index === undefined) {
                index = message.content.length;
                message.content.push({type: 'thinking', thinking: ''});
                reasoningIndexes.set(part.id, index);
                stream.push({
                  type: 'thinking_start',
                  contentIndex: index,
                  partial: message,
                });
              }
              const block = message.content[index];
              if (block?.type === 'thinking') {
                block.thinking += part.text;
                const sig = serializeProviderMetadata(part.providerMetadata);
                if (sig) {
                  block.thinkingSignature = sig;
                }
              }
              stream.push({
                type: 'thinking_delta',
                contentIndex: index,
                delta: part.text,
                partial: message,
              });
              break;
            }
            case 'reasoning-end': {
              const index = reasoningIndexes.get(part.id);
              if (index !== undefined) {
                const block = message.content[index];
                if (block?.type === 'thinking') {
                  const sig = serializeProviderMetadata(part.providerMetadata);
                  if (sig) {
                    block.thinkingSignature = sig;
                  }
                }
                stream.push({
                  type: 'thinking_end',
                  contentIndex: index,
                  content: block?.type === 'thinking' ? block.thinking : '',
                  partial: message,
                });
              }
              break;
            }
            case 'tool-input-start': {
              const index = message.content.length;
              const placeholder: ToolCall = {
                type: 'toolCall',
                id: part.id,
                name: part.toolName,
                arguments: {},
              };
              message.content.push(placeholder);
              toolIndexes.set(part.id, index);
              stream.push({
                type: 'toolcall_start',
                contentIndex: index,
                partial: message,
              });
              break;
            }
            case 'tool-input-delta': {
              const index = toolIndexes.get(part.id);
              if (index !== undefined) {
                stream.push({
                  type: 'toolcall_delta',
                  contentIndex: index,
                  delta: part.delta,
                  partial: message,
                });
              }
              break;
            }
            case 'tool-call': {
              if (!Object.hasOwn(tools, part.toolName) || part.invalid) {
                throw new Error('Invalid model tool call');
              }
              const parsedArgs = toolArguments.safeParse(part.input);
              if (!parsedArgs.success) {
                throw new Error('Invalid model tool call');
              }
              const toolCall: ToolCall = {
                type: 'toolCall',
                id: part.toolCallId,
                name: part.toolName,
                arguments: parsedArgs.data,
              };
              let index = toolIndexes.get(part.toolCallId);
              if (index === undefined) {
                index = message.content.length;
                message.content.push(toolCall);
                toolIndexes.set(part.toolCallId, index);
                stream.push({
                  type: 'toolcall_start',
                  contentIndex: index,
                  partial: message,
                });
              } else {
                message.content[index] = toolCall;
              }
              stream.push({
                type: 'toolcall_end',
                contentIndex: index,
                toolCall,
                partial: message,
              });
              break;
            }
            case 'finish-step': {
              finishReason = part.finishReason;
              stepUsage = part.usage;
              responseId = part.response.id;
              break;
            }
            case 'finish': {
              finishReason ??= part.finishReason;
              stepUsage ??= part.totalUsage;
              break;
            }
            case 'abort': {
              throw new DOMException('Model stream aborted', 'AbortError');
            }
            case 'error': {
              throw part.error;
            }
            default:
              break;
          }
        }

        if (finishReason !== 'stop' && finishReason !== 'tool-calls') {
          throw new Error('Incomplete model response');
        }
        message.stopReason = finishReason === 'tool-calls' ? 'toolUse' : 'stop';
        if (
          (message.stopReason === 'toolUse') !==
          message.content.some((part) => part.type === 'toolCall')
        ) {
          throw new Error('Inconsistent model tool calls');
        }
        const usageSummary = applyUsage(message, stepUsage);
        if (responseId) {
          message.responseId = responseId;
        }
        gatewayOptions.onAttempt?.({
          modelId: currentModel.id,
          provider: currentModel.provider,
          responseId: message.responseId,
          stopReason: message.stopReason,
          durationMs: Math.round(performance.now() - startedAt),
          ...usageSummary,
        });
        stream.push({type: 'done', reason: message.stopReason, message});
      } catch (error: unknown) {
        const aborted = Boolean(options?.signal?.aborted);
        const errorCode = classifyGatewayError(error, aborted);
        if (!aborted) {
          logger.warn(
            `Model call failed (${errorCode}) for ${currentModel.provider}/${currentModel.id}`,
          );
        }
        message.stopReason = aborted ? 'aborted' : 'error';
        message.errorMessage = errorCode;
        gatewayOptions.onAttempt?.({
          modelId: currentModel.id,
          provider: currentModel.provider,
          stopReason: message.stopReason,
          durationMs: Math.round(performance.now() - startedAt),
          usageKnown: false,
          errorCode,
        });
        stream.push({
          type: 'error',
          reason: message.stopReason,
          error: message,
        });
      } finally {
        stream.end();
      }
    };

    void run();
    return stream;
  };
  return {model, streamFn};
}
