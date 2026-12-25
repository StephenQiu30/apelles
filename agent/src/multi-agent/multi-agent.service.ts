import {Inject, Injectable} from '@nestjs/common';
import type {OnModuleInit} from '@nestjs/common';
import {contentText} from '@earendil-works/pi-ai/utils/text';
import {AssistantEntry, UsageDoc} from '@earendil-works/pi-durable';
import type {UsageState} from '@earendil-works/pi-durable';
import {agentConfig} from '../core/config/agent.config.js';
import type {AgentConfig} from '../core/config/agent.config.js';
import {ShutdownService} from '../core/lifecycle/shutdown.service.js';
import {
  DurableHarnessService,
  toChordContext,
} from '../pi/durable-harness.service.js';
import {ModelsService} from '../pi/models.service.js';
import {createResearchVerifyExtension} from './research-verify.task.js';
import type {
  ResearchBranchSummary,
  ResearchVerifyTaskResult,
} from './research-verify.task.js';
import {multiAgentRoles} from './roles.js';
import {createSubagentExtension} from './subagent.extension.js';

export interface MultiAgentRunRequest {
  readonly mode: 'delegated' | 'research_verify';
  readonly prompt: string;
  readonly subQuestions?: readonly string[];
  readonly requireVerification?: boolean;
  readonly maxTurns?: number;
  readonly timeoutMs?: number;
}

export interface MultiAgentRunOutcome {
  readonly conversationId: number;
  readonly mode: 'delegated' | 'research_verify';
  readonly status:
    'answered' | 'research_failed' | 'verification_failed' | 'cancelled';
  readonly answer: string;
  readonly branches: ResearchBranchSummary[];
  readonly missingBranches: string[];
  readonly failureReason?: string;
  readonly usage?: UsageState;
  readonly durationMs: number;
}

/**
 * Coordinates bounded multi-agent workflows natively on Pi Durable:
 * - `delegated`: coordinator Conversation using `SubagentExtension` (`delegate_subagent`).
 * - `research_verify`: durable `ResearchVerifyTask` fan-out / join / verify state machine.
 */
@Injectable()
export class MultiAgentService implements OnModuleInit {
  private readonly subagentExtension = createSubagentExtension();
  private readonly researchVerify = createResearchVerifyExtension([
    this.subagentExtension,
  ]);

  constructor(
    @Inject(agentConfig.KEY) private readonly config: AgentConfig,
    private readonly harnessService: DurableHarnessService,
    private readonly modelsService: ModelsService,
    private readonly shutdown: ShutdownService,
  ) {}

  onModuleInit(): void {
    this.harnessService.installExtension(this.subagentExtension);
    this.harnessService.installExtension(this.researchVerify.extension);
  }

  async run(
    request: MultiAgentRunRequest,
    signal: AbortSignal,
  ): Promise<MultiAgentRunOutcome> {
    const startedAt = performance.now();
    const model = this.modelsService.getDefaultModelRefOrThrow();
    this.modelsService.resolveModel(model);

    const timeoutMs = request.timeoutMs ?? this.config.timeoutMs;
    const effectiveSignal = AbortSignal.any([
      signal,
      this.shutdown.signal,
      AbortSignal.timeout(timeoutMs),
    ]);
    const ctx = toChordContext(effectiveSignal);
    const harness = this.harnessService.getHarness();

    const conversation = await harness.createConversation(
      {
        ownership: {kind: 'ownerless'},
        agent: {
          model,
          instructions: multiAgentRoles.coordinator.instructions,
          maxTurns:
            request.maxTurns ?? multiAgentRoles.coordinator.defaultMaxTurns,
        },
      },
      ctx,
    );

    if (request.mode === 'research_verify') {
      const taskId = await conversation.commit(
        (tx) =>
          tx.createTask(
            this.researchVerify.researchVerifyTask,
            {
              question: request.prompt,
              subQuestions: [...(request.subQuestions ?? [])],
              requireVerification: request.requireVerification ?? true,
              branchMaxTurns:
                request.maxTurns ?? multiAgentRoles.researcher.defaultMaxTurns,
            },
            {ownership: {kind: 'conversation'}},
          ),
        ctx,
      );
      const settledTask = await harness.waitForTask(taskId, ctx);
      const usage = await harness.snapshot(UsageDoc, conversation.id, ctx);
      const durationMs = Math.round(performance.now() - startedAt);
      if (settledTask.state.outcome.status === 'completed') {
        const res = settledTask.state.outcome
          .result as ResearchVerifyTaskResult;
        return {
          conversationId: Number(conversation.id),
          mode: 'research_verify',
          status: res.status,
          answer: res.answer,
          branches: res.branches,
          missingBranches: res.missingBranches,
          ...(res.failureReason ? {failureReason: res.failureReason} : {}),
          ...(usage ? {usage} : {}),
          durationMs,
        };
      }
      return {
        conversationId: Number(conversation.id),
        mode: 'research_verify',
        status:
          settledTask.state.outcome.status === 'aborted'
            ? 'cancelled'
            : 'research_failed',
        answer: '',
        branches: [],
        missingBranches: [],
        failureReason:
          settledTask.state.outcome.status === 'failed'
            ? settledTask.state.outcome.error.message
            : '工作流已取消',
        ...(usage ? {usage} : {}),
        durationMs,
      };
    }

    const submission = await conversation.submit(
      {type: 'input', content: request.prompt},
      ctx,
    );
    const settled = await submission.wait(ctx);
    const usage = await harness.snapshot(UsageDoc, conversation.id, ctx);
    const durationMs = Math.round(performance.now() - startedAt);

    if (settled.status !== 'done' || settled.type !== 'input') {
      return {
        conversationId: Number(conversation.id),
        mode: 'delegated',
        status:
          settled.status === 'unanswered' && settled.reason === 'aborted'
            ? 'cancelled'
            : 'research_failed',
        answer: '',
        branches: [],
        missingBranches: [],
        failureReason:
          settled.status === 'unanswered' ? settled.reason : settled.status,
        ...(usage ? {usage} : {}),
        durationMs,
      };
    }

    const answerEntry = await conversation.commit(
      (tx) => tx.entry(AssistantEntry, settled.answer),
      ctx,
    );
    const msg = answerEntry?.model?.[0];
    const answer =
      msg && msg.role === 'assistant' ? contentText(msg.content) : '';
    return {
      conversationId: Number(conversation.id),
      mode: 'delegated',
      status: 'answered',
      answer,
      branches: [],
      missingBranches: [],
      ...(usage ? {usage} : {}),
      durationMs,
    };
  }
}
