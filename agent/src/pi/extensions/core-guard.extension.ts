import {Logger} from '@nestjs/common';
import {
  AssistantEntry,
  defineExtension,
  GenerationTask,
  hook,
  section,
  ToolTask,
} from '@earendil-works/pi-durable';

const logger = new Logger('CoreGuardExtension');

const defaultDoomLoopLimit = 3;
const defaultMaxToolOutputChars = 16_000;

export const assistantBasePrompt =
  '你是学屿（apelles）的原生智能体助手。请优先依托可用工具、记忆与已加载技能给出准确答复；缺少依据时如实说明，不得编造来源。';

function stableSignature(name: string, args: unknown): string {
  try {
    return `${name}:${JSON.stringify(args)}`;
  } catch {
    return `${name}:[unserializable]`;
  }
}

function truncateText(text: string, maxChars: number): string {
  if (text.length <= maxChars) {
    return text;
  }
  const omitted = text.length - maxChars;
  return `${text.slice(0, maxChars)}\n[工具输出已截断，省略 ${omitted} 字符]`;
}

export interface CoreGuardOptions {
  readonly doomLoopLimit?: number;
  readonly maxToolOutputChars?: number;
}

/**
 * Pi Durable native core guard extension:
 * - Provides the base assistant preamble section.
 * - Detects and blocks consecutive identical tool calls directly from the durable transcript.
 * - Bounds overly large tool outputs before they enter the durable transcript.
 * - Logs run termination summaries via `onRunEnd`.
 */
export function createCoreGuardExtension(options: CoreGuardOptions = {}) {
  const doomLoopLimit = options.doomLoopLimit ?? defaultDoomLoopLimit;
  const maxToolOutputChars =
    options.maxToolOutputChars ?? defaultMaxToolOutputChars;

  return defineExtension({
    name: 'apelles.core-guard',
    sections: [section('preamble', () => assistantBasePrompt, {tag: false})],
    hooks: [
      hook(ToolTask, {
        beforeTool: async (call, api, context) => {
          if (doomLoopLimit <= 0) {
            return undefined;
          }
          const currentSignature = stableSignature(call.name, call.arguments);
          const recent = await api.entries(
            {order: 'descending'},
            Math.max(12, doomLoopLimit * 4),
            undefined,
            context,
          );
          let consecutive = 0;
          let stopped = false;
          for (const entry of recent.items) {
            if (!AssistantEntry.is(entry)) {
              continue;
            }
            const msg = entry.model?.[0];
            if (!msg || msg.role !== 'assistant') {
              continue;
            }
            const calls = msg.content.filter(
              (part) => part.type === 'toolCall',
            );
            if (calls.length === 0) {
              break;
            }
            for (const tc of [...calls].reverse()) {
              const sig = stableSignature(tc.name, tc.arguments);
              if (sig === currentSignature) {
                consecutive += 1;
              } else {
                stopped = true;
                break;
              }
            }
            if (stopped || consecutive > doomLoopLimit) {
              break;
            }
          }
          if (consecutive > doomLoopLimit) {
            return {
              block:
                '检测到连续重复调用相同工具与参数，请更换策略或直接基于已有结果作答。',
            };
          }
          return undefined;
        },
        afterTool: (_call, result) => {
          if (maxToolOutputChars <= 0 || !result.output) {
            return undefined;
          }
          let modified = false;
          const bounded = result.output.map((part) => {
            if (part.type === 'text' && part.text.length > maxToolOutputChars) {
              modified = true;
              return {
                ...part,
                text: truncateText(part.text, maxToolOutputChars),
              };
            }
            return part;
          });
          if (!modified) {
            return undefined;
          }
          return {...result, output: bounded};
        },
      }),
      hook(GenerationTask, {
        onRunEnd: (end, api) => {
          if (end.kind === 'unanswered') {
            logger.warn(
              `Conversation ${String(api.conversationId)} ended unanswered: ${end.reason}` +
                (end.detail ? ` (${end.detail})` : ''),
            );
          }
        },
      }),
    ],
  });
}
