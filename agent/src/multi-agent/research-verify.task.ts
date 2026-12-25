import {contentText} from '@earendil-works/pi-ai/utils/text';
import {
  AssistantEntry,
  configure,
  defineExtension,
  defineTask,
  SubmissionSettled,
} from '@earendil-works/pi-durable';
import type {
  ConversationId,
  Extension,
  Task,
  TaskId,
} from '@earendil-works/pi-durable';
import {multiAgentRoles} from './roles.js';

// eslint-disable-next-line @typescript-eslint/consistent-type-definitions
export type BranchChildInput = {
  role: 'researcher' | 'verifier';
  prompt: string;
  maxTurns: number;
};

// eslint-disable-next-line @typescript-eslint/consistent-type-definitions
export type BranchChildResult = {
  childConversationId: number;
  role: 'researcher' | 'verifier';
  text: string;
};

type BranchChildCheckpoint =
  {phase: 'start'} | {phase: 'collect'; childConversationId: number};

// eslint-disable-next-line @typescript-eslint/consistent-type-definitions
export type ResearchVerifyTaskInput = {
  question: string;
  subQuestions: string[];
  requireVerification: boolean;
  branchMaxTurns: number;
};

// eslint-disable-next-line @typescript-eslint/consistent-type-definitions
export type ResearchBranchSummary = {
  branchTask: string;
  status: 'succeeded' | 'failed' | 'aborted';
  childConversationId?: number;
  text?: string;
  error?: string;
};

// eslint-disable-next-line @typescript-eslint/consistent-type-definitions
export type ResearchVerifyTaskResult = {
  status: 'answered' | 'research_failed' | 'verification_failed';
  answer: string;
  branches: ResearchBranchSummary[];
  missingBranches: string[];
  verificationText?: string;
  failureReason?: string;
};

type ResearchVerifyCheckpoint =
  | {phase: 'fanout'}
  | {
      phase: 'join_and_verify';
      branchTaskIds: number[];
    }
  | {
      phase: 'finalize';
      branches: ResearchBranchSummary[];
      missingBranches: string[];
      verifierTaskId: number;
    };

function asTaskId(id: number): TaskId {
  return id as unknown as TaskId;
}

/**
 * 100% Pi Durable native fan-out / join / verify orchestrator extension.
 * Monotonically removes `excludedExtensions` (e.g. `SubagentExtension`) from
 * every child conversation so researcher/verifier branches cannot recursively re-delegate.
 */
export function createResearchVerifyExtension(
  excludedExtensions: readonly Extension[] = [],
): {
  readonly extension: Extension;
  readonly researchVerifyTask: Task<
    ResearchVerifyTaskInput,
    ResearchVerifyCheckpoint,
    ResearchVerifyTaskResult,
    object
  >;
} {
  const branchTask = defineTask<
    BranchChildInput,
    BranchChildCheckpoint,
    BranchChildResult
  >({
    name: 'apelles.subagent_branch',
    version: 1,
    initial: () => ({phase: 'start'}),
    phases: {
      start: async (task, runtime, context) => {
        let childId: ConversationId | undefined;
        await runtime.commit(async (tx) => {
          const existing = (
            await tx.scanConversations({ownerTaskId: task.id}, 1)
          ).items[0];
          const convId =
            existing?.id ??
            (
              await tx.createConversation({
                ownership: {kind: 'task', taskId: task.id},
              })
            ).id;
          const rolePolicy = multiAgentRoles[task.input.role];
          await configure(tx, convId, {
            instructions: rolePolicy.instructions,
            maxTurns: task.input.maxTurns,
            ...(excludedExtensions.length > 0
              ? {extensions: {remove: [...excludedExtensions]}}
              : {}),
          });
          childId = convId;
          return undefined;
        }, context);

        if (childId === undefined) {
          throw new Error('无法创建子智能体会话');
        }
        const childConv = await runtime.conversation(childId, context);
        if (!childConv) {
          throw new Error(`子会话 ${String(childId)} 不存在`);
        }
        await childConv.submit(
          {
            type: 'input',
            content: task.input.prompt,
            requestId: `branch:${String(task.id)}`,
            notify: {taskId: task.id, key: 'settled'},
          },
          context,
        );

        const resolvedChildId = Number(childId);
        await runtime.commit(
          () => ({
            status: 'sleeping',
            signals: [SubmissionSettled.key('settled')],
            checkpoint: {
              phase: 'collect',
              childConversationId: resolvedChildId,
            },
          }),
          context,
        );
      },
      collect: async (task, runtime, context) => {
        const state = await runtime.readSignal(
          SubmissionSettled,
          'settled',
          context,
        );
        if (state?.kind !== 'value' || state.value.status !== 'done') {
          const reason =
            state?.kind === 'value' && state.value.status === 'unanswered'
              ? state.value.reason
              : 'subagent_incomplete';
          await runtime.commit(
            () => ({
              status: 'terminal',
              outcome: {status: 'failed', error: {message: reason}},
            }),
            context,
          );
          return;
        }
        if (state.value.type !== 'input') {
          await runtime.commit(
            () => ({
              status: 'terminal',
              outcome: {
                status: 'failed',
                error: {message: 'unexpected_submission'},
              },
            }),
            context,
          );
          return;
        }

        const answerId = state.value.answer;
        await runtime.commit(async (tx) => {
          const answerEntry = await tx.entry(AssistantEntry, answerId);
          const msg = answerEntry?.model?.[0];
          const text =
            msg && msg.role === 'assistant' ? contentText(msg.content) : '';
          return {
            status: 'terminal',
            outcome: {
              status: 'completed',
              result: {
                childConversationId: task.state.checkpoint.childConversationId,
                role: task.input.role,
                text,
              },
            },
          };
        }, context);
      },
    },
    abort: (_task, runtime, context) =>
      runtime.commit(
        () => ({status: 'terminal', outcome: {status: 'aborted'}}),
        context,
      ),
  });

  const researchVerifyTask = defineTask<
    ResearchVerifyTaskInput,
    ResearchVerifyCheckpoint,
    ResearchVerifyTaskResult
  >({
    name: 'apelles.research_verify',
    version: 1,
    initial: () => ({phase: 'fanout'}),
    phases: {
      fanout: async (task, runtime, context) => {
        const questions =
          task.input.subQuestions.length > 0
            ? task.input.subQuestions
            : [task.input.question];

        await runtime.commit(async (tx) => {
          const ids: TaskId[] = [];
          for (const subQuestion of questions) {
            const childTaskId = await tx.createTask(
              branchTask,
              {
                role: 'researcher' as const,
                prompt: subQuestion,
                maxTurns: task.input.branchMaxTurns,
              },
              {ownership: {kind: 'task', taskId: task.id}},
            );
            ids.push(childTaskId);
          }
          return {
            status: 'waiting',
            on: ids,
            policy: 'allSettled',
            checkpoint: {
              phase: 'join_and_verify',
              branchTaskIds: ids.map(Number),
            },
          };
        }, context);
      },
      join_and_verify: async (task, runtime, context) => {
        const ids = task.state.checkpoint.branchTaskIds.map(asTaskId);
        const outcomes = await runtime.outcomes(ids, context);
        const questions =
          task.input.subQuestions.length > 0
            ? task.input.subQuestions
            : [task.input.question];

        const branches: ResearchBranchSummary[] = [];
        const missingBranches: string[] = [];

        for (let i = 0; i < ids.length; i++) {
          const branchTaskName = questions[i] ?? task.input.question;
          const outcome = outcomes[i];
          if (outcome?.status === 'completed') {
            const res = outcome.result as BranchChildResult;
            branches.push({
              branchTask: branchTaskName,
              status: 'succeeded',
              childConversationId: res.childConversationId,
              text: res.text,
            });
          } else {
            missingBranches.push(branchTaskName);
            branches.push({
              branchTask: branchTaskName,
              status: outcome?.status === 'aborted' ? 'aborted' : 'failed',
              error:
                outcome?.status === 'failed'
                  ? outcome.error.message
                  : 'research_failed',
            });
          }
        }

        const succeeded = branches.filter(
          (b): b is ResearchBranchSummary & {text: string} =>
            b.status === 'succeeded' && typeof b.text === 'string',
        );
        if (succeeded.length === 0) {
          await runtime.commit(
            () => ({
              status: 'terminal',
              outcome: {
                status: 'completed',
                result: {
                  status: 'research_failed',
                  answer: '',
                  branches,
                  missingBranches,
                  failureReason: '所有取证分支均未完成，无法交付可靠结论',
                },
              },
            }),
            context,
          );
          return;
        }

        if (!task.input.requireVerification) {
          await runtime.commit(
            () => ({
              status: 'terminal',
              outcome: {
                status: 'completed',
                result: {
                  status: 'answered',
                  answer: succeeded.map((b) => b.text).join('\n\n'),
                  branches,
                  missingBranches,
                },
              },
            }),
            context,
          );
          return;
        }

        const evidencePacket = [
          `原始问题：${task.input.question}`,
          ...succeeded.map(
            (b, idx) =>
              `[取证分支 ${String(idx + 1)}: ${b.branchTask}]\n${b.text}`,
          ),
          ...(missingBranches.length > 0
            ? [`[缺失分支（取证未完成）]：${missingBranches.join('；')}`]
            : []),
        ].join('\n\n');

        await runtime.commit(async (tx) => {
          const verifierTaskId = await tx.createTask(
            branchTask,
            {
              role: 'verifier' as const,
              prompt: `${evidencePacket}\n\n请复核以上所有取证陈述与原文引用，标注每条结论为 supported / contradicted / insufficient，并给出最终简洁结论。`,
              maxTurns: task.input.branchMaxTurns,
            },
            {ownership: {kind: 'task', taskId: task.id}},
          );
          return {
            status: 'waiting',
            on: [verifierTaskId],
            policy: 'allSettled',
            checkpoint: {
              phase: 'finalize',
              branches,
              missingBranches,
              verifierTaskId: Number(verifierTaskId),
            },
          };
        }, context);
      },
      finalize: async (task, runtime, context) => {
        const verifierId = asTaskId(task.state.checkpoint.verifierTaskId);
        const outcomes = await runtime.outcomes([verifierId], context);
        const outcome = outcomes[0];

        if (outcome?.status === 'completed') {
          const res = outcome.result as BranchChildResult;
          await runtime.commit(
            () => ({
              status: 'terminal',
              outcome: {
                status: 'completed',
                result: {
                  status: 'answered',
                  answer: res.text,
                  branches: task.state.checkpoint.branches,
                  missingBranches: task.state.checkpoint.missingBranches,
                  verificationText: res.text,
                },
              },
            }),
            context,
          );
          return;
        }

        const reason =
          outcome?.status === 'failed'
            ? `必需复核步骤未完成: ${outcome.error.message}`
            : '必需复核步骤未完成';
        await runtime.commit(
          () => ({
            status: 'terminal',
            outcome: {
              status: 'completed',
              result: {
                status: 'verification_failed',
                answer: '',
                branches: task.state.checkpoint.branches,
                missingBranches: task.state.checkpoint.missingBranches,
                failureReason: reason,
              },
            },
          }),
          context,
        );
      },
    },
    abort: (_task, runtime, context) =>
      runtime.commit(
        () => ({status: 'terminal', outcome: {status: 'aborted'}}),
        context,
      ),
  });

  return {
    extension: defineExtension({
      name: 'apelles.research-verify',
      tasks: [branchTask, researchVerifyTask],
    }),
    researchVerifyTask,
  };
}
