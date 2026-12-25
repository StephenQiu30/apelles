import {contentText} from '@earendil-works/pi-ai/utils/text';
import {
  AssistantEntry,
  configure,
  defineExtension,
  defineTool,
  SubmissionSettled,
} from '@earendil-works/pi-durable';
import type {Extension} from '@earendil-works/pi-durable';
import {int, obj, oneOf, opt, str} from '@earendil-works/pi-schema';
import {multiAgentRoles} from './roles.js';

const delegateParams = obj({
  role: oneOf(['researcher', 'verifier']),
  task: str({
    minLength: 1,
    maxLength: 4096,
    description: '清晰、自包含的子任务说明',
  }),
  contextPacket: opt(
    str({maxLength: 16_000, description: '提供给子智能体的候选陈述或背景摘要'}),
  ),
  maxTurns: opt(int({minimum: 1, maximum: 8})),
});

/**
 * 100% Pi Durable native subagent delegation extension:
 * - `replay: 'safe'` tool spawns a task-owned child Conversation (`ownership: { kind: 'task', taskId }`).
 * - Monotonically removes the subagent extension from the child to guarantee single-layer depth.
 * - Submits with `notify: { taskId, key: 'settled' }` and parks on `SubmissionSettled` signal
 *   (zero held process state, crash-resumable, automatic parent->child abort cascade).
 */
export function createSubagentExtension(): Extension {
  const extensionRef: {current?: Extension} = {};

  const delegateTool = defineTool<
    typeof delegateParams,
    {childConversationId: number; role: string}
  >({
    name: 'delegate_subagent',
    description:
      '将子问题委派给独立子智能体执行。支持 researcher（只读取证）与 verifier（独立复核）。子智能体不可再次委派。',
    parameters: delegateParams,
    replay: 'safe',
    execute: async (args, api, context) => {
      const settledSignal = await api.readSignal(
        SubmissionSettled,
        'settled',
        context,
      );

      // Re-acquire or create the task-owned child conversation idempotently.
      const childId = await api.commit(async (tx) => {
        const existing = (
          await tx.scanConversations({ownerTaskId: api.taskId}, 1)
        ).items[0];
        if (existing !== undefined) {
          return existing.id;
        }
        const created = await tx.createConversation({
          ownership: {kind: 'task', taskId: api.taskId},
        });
        const rolePolicy = multiAgentRoles[args.role];
        await configure(tx, created.id, {
          instructions: rolePolicy.instructions,
          maxTurns: args.maxTurns ?? rolePolicy.defaultMaxTurns,
          ...(extensionRef.current
            ? {extensions: {remove: [extensionRef.current]}}
            : {}),
        });
        return created.id;
      }, context);

      await api.details(
        {childConversationId: Number(childId), role: args.role},
        context,
      );

      if (settledSignal?.kind === 'value') {
        const settled = settledSignal.value;
        if (settled.status !== 'done' || settled.type !== 'input') {
          return {
            output: [
              {
                type: 'text',
                text: JSON.stringify({
                  childConversationId: Number(childId),
                  role: args.role,
                  status: settled.status,
                  reason:
                    settled.status === 'unanswered' ? settled.reason : 'failed',
                }),
              },
            ],
            isError: true,
          };
        }
        const answerEntry = await api.commit(
          (tx) => tx.entry(AssistantEntry, settled.answer),
          context,
        );
        const msg = answerEntry?.model?.[0];
        const text =
          msg && msg.role === 'assistant' ? contentText(msg.content) : '';
        return {
          output: [
            {
              type: 'text',
              text: JSON.stringify({
                childConversationId: Number(childId),
                role: args.role,
                status: 'succeeded',
                text,
              }),
            },
          ],
          details: {childConversationId: Number(childId), role: args.role},
        };
      }

      const childConv = await api.conversation(childId, context);
      if (!childConv) {
        throw new Error(`无法访问子会话 ${String(childId)}`);
      }
      const prompt = args.contextPacket
        ? `${args.contextPacket}\n\n当前子任务：${args.task}`
        : args.task;

      await childConv.submit(
        {
          type: 'input',
          content: prompt,
          requestId: `subagent:${String(api.taskId)}`,
          notify: {taskId: api.taskId, key: 'settled'},
        },
        context,
      );

      return {
        kind: 'sleep',
        signals: [SubmissionSettled.key('settled')],
      };
    },
  });

  const ext = defineExtension({
    name: 'apelles.subagent',
    tools: [delegateTool],
  });
  extensionRef.current = ext;
  return ext;
}
