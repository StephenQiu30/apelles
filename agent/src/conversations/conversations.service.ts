import {
  BadRequestException,
  Inject,
  Injectable,
  NotFoundException,
} from '@nestjs/common';
import type {MessageEvent} from '@nestjs/common';
import {contentText} from '@earendil-works/pi-ai/utils/text';
import {
  AgentDoc,
  AssistantEntry,
  configure,
  LiveDoc,
  UsageDoc,
  UserEntry,
} from '@earendil-works/pi-durable';
import type {
  Conversation,
  ConversationId,
  EntryId,
  LiveState,
  ModelRef,
  SubmissionDraft,
  TaskId,
  UsageState,
} from '@earendil-works/pi-durable';
import {Observable} from 'rxjs';
import {agentConfig} from '../core/config/agent.config.js';
import type {AgentConfig} from '../core/config/agent.config.js';
import {ShutdownService} from '../core/lifecycle/shutdown.service.js';
import {McpService} from '../mcp/mcp.service.js';
import {MemoryScopeDoc} from '../memory/memory.extension.js';
import type {MemorySourceRef} from '../memory/memory.service.js';
import {
  DurableHarnessService,
  toChordContext,
} from '../pi/durable-harness.service.js';
import {
  computeApprovalKey,
  ToolApprovalSignal,
} from '../pi/extensions/approval-gate.extension.js';
import {ModelsService} from '../pi/models.service.js';
import {PrismaService} from '../prisma/prisma.service.js';
import {IntentRouterService} from '../routing/intent-router.service.js';
import type {
  IntentMode,
  RouteDecision,
} from '../routing/intent-router.service.js';
import {PinnedSkillsDoc} from '../skills/skills.extension.js';
import {SkillsService} from '../skills/skills.service.js';

export interface EnsureConversationInput {
  readonly workspaceId?: string;
  readonly userId?: string;
  readonly sessionKey?: string;
  readonly role?: string;
  readonly model?: ModelRef;
  readonly maxTurns?: number;
  readonly allowedSkillIds?: readonly string[];
  readonly revokedSourceRefs?: readonly MemorySourceRef[];
  readonly enableMemory?: boolean;
}

export interface SubmitConversationInput {
  readonly type: 'input' | 'continue';
  readonly content?: string;
  readonly requestId?: string;
  readonly whenBusy?: 'steer' | 'followUp' | 'reject';
  readonly whenIdle?: 'run' | 'reject';
  readonly forcedMode?: IntentMode;
  readonly revokedSourceRefs?: readonly MemorySourceRef[];
  readonly wait?: boolean;
}

export interface RunSyncRequest {
  readonly prompt: string;
  readonly sessionId?: string;
  readonly workspaceId?: string;
  readonly userId?: string;
  readonly requestId?: string;
  readonly enableMemory?: boolean;
  readonly allowedSkillIds?: readonly string[];
  readonly forcedMode?: IntentMode;
  readonly revokedSourceRefs?: readonly MemorySourceRef[];
}

export interface RunSyncOutcome {
  readonly conversationId: number;
  readonly submissionId: number;
  readonly text: string;
  readonly turns: number;
  readonly route: RouteDecision;
  readonly usage?: UsageState;
}

function asConversationId(id: number): ConversationId {
  return id as unknown as ConversationId;
}

function asEntryId(id: number): EntryId {
  return id as unknown as EntryId;
}

function asTaskId(id: number): TaskId {
  return id as unknown as TaskId;
}

/**
 * Coordinates Pi Durable conversations backed strictly by Prisma + PostgreSQL:
 * - Single-transaction atomic `admit(tx)` + `configure(tx)` + doc updates.
 * - Native NestJS `@Sse()` streaming directly over Pi Durable `conversation.watch()`.
 * - HITL signal delivery, conversation inspection, and runtime task-graph diagnostics.
 */
@Injectable()
export class ConversationsService {
  constructor(
    @Inject(agentConfig.KEY) private readonly config: AgentConfig,
    private readonly prisma: PrismaService,
    private readonly harnessService: DurableHarnessService,
    private readonly modelsService: ModelsService,
    private readonly shutdown: ShutdownService,
    private readonly router: IntentRouterService,
    private readonly skills: SkillsService,
    private readonly mcp: McpService,
  ) {}

  async ensureConversation(
    input: EnsureConversationInput,
    signal?: AbortSignal,
  ): Promise<Conversation> {
    const harness = this.harnessService.getHarness();
    const ctx = toChordContext(signal);
    const model = input.model ?? this.modelsService.getDefaultModelRefOrThrow();
    this.modelsService.resolveModel(model);

    if (input.workspaceId && input.userId && input.sessionKey) {
      const existingRow = await this.prisma.agentConversationMeta.findUnique({
        where: {
          workspaceId_userId_sessionKey: {
            workspaceId: input.workspaceId,
            userId: input.userId,
            sessionKey: input.sessionKey,
          },
        },
        select: {conversationId: true},
      });
      if (existingRow) {
        const existing = await harness.conversation(
          asConversationId(Number(existingRow.conversationId)),
          ctx,
        );
        if (existing) {
          return existing;
        }
      }
    }

    const created = await harness.createConversation(
      {
        ownership: {kind: 'ownerless'},
        agent: {
          model,
          maxTurns: input.maxTurns ?? this.config.maxTurns,
        },
        init: async (tx, conversationId) => {
          if (
            input.workspaceId &&
            input.userId &&
            input.enableMemory !== false
          ) {
            const scopeDoc = await tx.doc(MemoryScopeDoc, conversationId);
            scopeDoc.enabled = true;
            scopeDoc.workspaceId = input.workspaceId;
            scopeDoc.userId = input.userId;
            scopeDoc.revokedSourceRefs = (input.revokedSourceRefs ?? []).map(
              (ref) => ({sourceId: ref.sourceId, versionId: ref.versionId}),
            );
          }
          if (input.allowedSkillIds && input.allowedSkillIds.length > 0) {
            const skillsDoc = await tx.doc(PinnedSkillsDoc, conversationId);
            skillsDoc.allowedSkillIds = [...input.allowedSkillIds];
          }
        },
      },
      ctx,
    );

    if (input.workspaceId && input.userId && input.sessionKey) {
      await this.prisma.agentConversationMeta.upsert({
        where: {
          workspaceId_userId_sessionKey: {
            workspaceId: input.workspaceId,
            userId: input.userId,
            sessionKey: input.sessionKey,
          },
        },
        create: {
          conversationId: BigInt(created.id),
          workspaceId: input.workspaceId,
          userId: input.userId,
          sessionKey: input.sessionKey,
          role: input.role ?? 'assistant',
        },
        update: {
          conversationId: BigInt(created.id),
          role: input.role ?? 'assistant',
        },
      });
    }

    return created;
  }

  async getConversationOrThrow(
    conversationId: number,
    signal?: AbortSignal,
  ): Promise<Conversation> {
    const harness = this.harnessService.getHarness();
    const conversation = await harness.conversation(
      asConversationId(conversationId),
      toChordContext(signal),
    );
    if (!conversation) {
      throw new NotFoundException({
        error: `未找到会话 ${String(conversationId)}`,
      });
    }
    return conversation;
  }

  /** Returns committed transcript entries, agent configuration, live status, and token/cost usage. */
  async getConversationDetails(conversationId: number, signal?: AbortSignal) {
    const conversation = await this.getConversationOrThrow(
      conversationId,
      signal,
    );
    const ctx = toChordContext(signal);
    const harness = this.harnessService.getHarness();
    const [page, live, usage, agent, meta] = await Promise.all([
      conversation.entries({order: 'ascending'}, 100, undefined, ctx),
      harness.snapshot(LiveDoc, conversation.id, ctx),
      harness.snapshot(UsageDoc, conversation.id, ctx),
      harness.snapshot(AgentDoc, conversation.id, ctx),
      this.prisma.agentConversationMeta.findUnique({
        where: {conversationId: BigInt(conversationId)},
      }),
    ]);

    const messages = page.items.flatMap((entry) => {
      if (UserEntry.is(entry)) {
        const msg = entry.model?.[0];
        const text = msg && msg.role === 'user' ? contentText(msg.content) : '';
        return [{entryId: Number(entry.id), role: 'user', text}];
      }
      if (AssistantEntry.is(entry)) {
        const msg = entry.model?.[0];
        const text =
          msg && msg.role === 'assistant' ? contentText(msg.content) : '';
        return [{entryId: Number(entry.id), role: 'assistant', text}];
      }
      return [];
    });

    return {
      conversationId,
      ...(meta
        ? {
            workspaceId: meta.workspaceId,
            userId: meta.userId,
            sessionKey: meta.sessionKey,
            role: meta.role,
          }
        : {}),
      busy: live?.run !== undefined,
      turns: live?.run?.turns ?? 0,
      model: agent?.model,
      thinkingLevel: agent?.thinkingLevel,
      messages,
      ...(usage ? {usage} : {}),
      ...(live?.runFailure ? {runFailure: live.runFailure} : {}),
    };
  }

  /** Exposes Pi Durable's native runtime inspection (live & blocked tasks, wake schedule). */
  async inspectRuntime(signal?: AbortSignal) {
    const harness = this.harnessService.getHarness();
    const ctx = toChordContext(signal);
    const [inspection, usage] = await Promise.all([
      harness.inspect(ctx),
      harness.usage(ctx),
    ]);
    return {
      wake: harness.wake(),
      inspection,
      usage,
    };
  }

  async submit(
    conversationId: number,
    input: SubmitConversationInput,
    signal?: AbortSignal,
  ) {
    const conversation = await this.getConversationOrThrow(
      conversationId,
      signal,
    );
    const effectiveSignal = signal
      ? AbortSignal.any([signal, this.shutdown.signal])
      : this.shutdown.signal;
    const ctx = toChordContext(effectiveSignal);
    const harness = this.harnessService.getHarness();

    if (input.type === 'input') {
      const content = input.content?.trim() ?? '';
      if (!content) {
        throw new BadRequestException({
          error: 'input 提交必须提供非空 content',
        });
      }
      const {submissionId, route} = await this.admitInputAtomically(
        conversation,
        {
          content,
          ...(input.requestId ? {requestId: input.requestId} : {}),
          ...(input.whenBusy ? {whenBusy: input.whenBusy} : {}),
          ...(input.whenIdle === 'reject' ? {whenIdle: 'reject'} : {}),
        },
        input.forcedMode,
        input.revokedSourceRefs,
        effectiveSignal,
      );
      if (!input.wait) {
        return {
          conversationId,
          submissionId: Number(submissionId),
          status: 'submitted' as const,
          route,
        };
      }
      const submission = await harness.submission(submissionId, ctx);
      if (!submission) {
        throw new Error(`无法定位提交 ${String(submissionId)}`);
      }
      return this.waitForSubmission(
        conversation,
        submission,
        route,
        effectiveSignal,
      );
    }

    const submission = await conversation.submit({type: 'continue'}, ctx);
    if (!input.wait) {
      return {
        conversationId,
        submissionId: Number(submission.id),
        status: 'submitted' as const,
      };
    }
    return this.waitForSubmission(
      conversation,
      submission,
      undefined,
      effectiveSignal,
    );
  }

  /**
   * Native NestJS `@Sse()` stream backed directly by Pi Durable `conversation.watch()`.
   * Projects transcript entries, partial assistant text, tool slots, compactions,
   * usage updates, run failures, and idle transitions without ever leaking raw CoT.
   */
  stream(
    conversationId: number,
    fromEntryId?: number,
  ): Observable<MessageEvent> {
    return new Observable<MessageEvent>((subscriber) => {
      const controller = new AbortController();
      const ctx = toChordContext(
        AbortSignal.any([controller.signal, this.shutdown.signal]),
      );
      let watchHandle: Awaited<ReturnType<Conversation['watch']>> | undefined;
      let lastPartialText = '';
      let lastSeenEntryId = fromEntryId ?? 0;
      let wasBusy = false;
      let lastUsageJson = '';

      const emit = (type: string, data: Record<string, unknown>) => {
        if (!subscriber.closed) {
          subscriber.next({type, data});
        }
      };

      const projectView = (
        view: Awaited<ReturnType<Conversation['watch']>>['value'],
      ) => {
        for (const entry of view.entries) {
          const eid = Number(entry.id);
          if (eid <= lastSeenEntryId) {
            continue;
          }
          lastSeenEntryId = eid;
          if (AssistantEntry.is(entry)) {
            const msg = entry.model?.[0];
            if (msg && msg.role === 'assistant') {
              const text = contentText(msg.content);
              if (text) {
                emit('assistant_message', {entryId: eid, text});
              }
            }
          }
        }

        const live = view.docs['pi.live'] as LiveState | undefined;
        if (live?.generation?.message) {
          const partialText = contentText(live.generation.message.content);
          if (
            partialText.length > lastPartialText.length &&
            partialText.startsWith(lastPartialText)
          ) {
            emit('text_delta', {
              delta: partialText.slice(lastPartialText.length),
            });
          }
          lastPartialText = partialText;
        } else {
          lastPartialText = '';
        }

        if (live?.tools && live.tools.length > 0) {
          emit('tool_status', {
            tools: live.tools.map((slot) => ({
              taskId:
                slot.taskId !== undefined ? Number(slot.taskId) : undefined,
              callId: slot.callId,
              name: slot.name,
              status: slot.status,
            })),
          });
        }

        if (live?.compactions && live.compactions.length > 0) {
          emit('compaction', {
            compactions: live.compactions.map((c) => ({
              taskId: Number(c.taskId),
              trigger: c.trigger,
              blocking: c.blocking,
              attempt: c.attempt,
            })),
          });
        }

        const usage = view.docs['pi.usage'] as UsageState | undefined;
        if (usage) {
          const serialized = JSON.stringify(usage);
          if (serialized !== lastUsageJson) {
            lastUsageJson = serialized;
            emit('usage', {usage});
          }
        }

        if (live?.runFailure) {
          emit('run_failure', {
            reason: live.runFailure.reason,
            detail: live.runFailure.detail,
          });
        }

        const isBusy = live?.run !== undefined;
        if (wasBusy && !isBusy) {
          emit('idle', {conversationId});
        }
        wasBusy = isBusy;
      };

      void (async () => {
        try {
          const conversation = await this.getConversationOrThrow(
            conversationId,
            controller.signal,
          );
          watchHandle = await conversation.watch(
            ctx,
            fromEntryId !== undefined
              ? {from: asEntryId(fromEntryId)}
              : undefined,
          );
          const initialLive = watchHandle.value.docs['pi.live'] as
            LiveState | undefined;
          wasBusy = initialLive?.run !== undefined;
          emit('snapshot', {
            conversationId,
            entryCount: watchHandle.value.entries.length,
            busy: wasBusy,
          });
          projectView(watchHandle.value);
          watchHandle.start(async (call) => {
            if (call.kind === 'value') {
              projectView(call.value);
            }
          });
          void watchHandle.closed.then((end) => {
            if (!subscriber.closed) {
              if (end.kind === 'failed') {
                emit('error', {error: '会话观察流中断'});
              }
              subscriber.complete();
            }
          });
        } catch (error) {
          if (!subscriber.closed) {
            subscriber.error(error);
          }
        }
      })();

      return () => {
        controller.abort();
        if (watchHandle) {
          void watchHandle.stop().catch(() => {});
        }
      };
    });
  }

  async abort(conversationId: number, signal?: AbortSignal) {
    const conversation = await this.getConversationOrThrow(
      conversationId,
      signal,
    );
    const result = await conversation.abort(toChordContext(signal));
    return {
      conversationId,
      withdrawnCount: result.withdrawn.length,
    };
  }

  async compact(
    conversationId: number,
    instructions?: string,
    signal?: AbortSignal,
  ) {
    const conversation = await this.getConversationOrThrow(
      conversationId,
      signal,
    );
    const taskId = await conversation.compact(
      instructions,
      toChordContext(signal),
    );
    return {
      conversationId,
      taskId: Number(taskId),
    };
  }

  async deliverApprovalSignal(
    taskId: number,
    input: {
      readonly toolName?: string;
      readonly args?: unknown;
      readonly key?: string;
      readonly allow: boolean;
      readonly reason?: string;
    },
    signal?: AbortSignal,
  ) {
    const key =
      input.key ??
      (input.toolName
        ? computeApprovalKey(input.toolName, input.args)
        : undefined);
    if (!key) {
      throw new BadRequestException({
        error: '请提供信号 key 或 toolName/args 以定位审批门禁',
      });
    }
    const harness = this.harnessService.getHarness();
    const result = await harness.signal(
      asTaskId(taskId),
      ToolApprovalSignal,
      key,
      {
        allow: input.allow,
        ...(input.reason ? {reason: input.reason} : {}),
      },
      toChordContext(signal),
    );
    return {taskId, key, result};
  }

  /** Backward-compatible single-call synchronous run powered by Pi Durable atomic admit. */
  async runSync(
    request: RunSyncRequest,
    signal: AbortSignal,
  ): Promise<RunSyncOutcome> {
    const effectiveSignal = AbortSignal.any([
      signal,
      this.shutdown.signal,
      AbortSignal.timeout(this.config.timeoutMs),
    ]);
    const conversation = await this.ensureConversation(
      {
        ...(request.workspaceId ? {workspaceId: request.workspaceId} : {}),
        ...(request.userId ? {userId: request.userId} : {}),
        ...(request.sessionId ? {sessionKey: request.sessionId} : {}),
        ...(request.allowedSkillIds
          ? {allowedSkillIds: request.allowedSkillIds}
          : {}),
        ...(request.revokedSourceRefs
          ? {revokedSourceRefs: request.revokedSourceRefs}
          : {}),
        ...(request.enableMemory !== undefined
          ? {enableMemory: request.enableMemory}
          : {}),
      },
      effectiveSignal,
    );

    const {submissionId, route} = await this.admitInputAtomically(
      conversation,
      {
        content: request.prompt,
        ...(request.requestId ? {requestId: request.requestId} : {}),
      },
      request.forcedMode,
      request.revokedSourceRefs,
      effectiveSignal,
    );
    const harness = this.harnessService.getHarness();
    const submission = await harness.submission(
      submissionId,
      toChordContext(effectiveSignal),
    );
    if (!submission) {
      throw new Error(`无法定位提交 ${String(submissionId)}`);
    }
    const settled = await this.waitForSubmission(
      conversation,
      submission,
      route,
      effectiveSignal,
    );
    return {
      conversationId: Number(conversation.id),
      submissionId: Number(submission.id),
      text: settled.text,
      turns: settled.turns,
      route,
      ...(settled.usage ? {usage: settled.usage} : {}),
    };
  }

  /**
   * Executes routing, `admit(tx, draft)`, `configure(tx, {thinkingLevel})`,
   * and document updates inside ONE single atomic Pi Durable commit.
   */
  private async admitInputAtomically(
    conversation: Conversation,
    draftInput: {
      readonly content: string;
      readonly requestId?: string;
      readonly whenBusy?: 'steer' | 'followUp' | 'reject';
      readonly whenIdle?: 'reject';
    },
    forcedMode: IntentMode | undefined,
    revokedSourceRefs: readonly MemorySourceRef[] | undefined,
    signal: AbortSignal,
  ) {
    const ctx = toChordContext(signal);
    const skillCatalog = await this.skills.listCatalog();
    const route = this.router.route({
      prompt: draftInput.content,
      ...(forcedMode ? {forcedMode} : {}),
      availableSkills: skillCatalog,
      hasExternalTools: this.mcp.hasRegisteredTools(),
    });

    const draft: SubmissionDraft = {
      type: 'input',
      content: draftInput.content,
      ...(draftInput.requestId ? {requestId: draftInput.requestId} : {}),
      ...(draftInput.whenBusy ? {whenBusy: draftInput.whenBusy} : {}),
      ...(draftInput.whenIdle ? {whenIdle: draftInput.whenIdle} : {}),
    };

    const submissionId = await conversation.commit(async (tx) => {
      // `admit` must precede any table writes; document edits (`configure` / `tx.doc`) are safe before/after.
      const id = await conversation.admit(tx, draft);
      await configure(tx, conversation.id, {
        thinkingLevel: route.thinkingLevel,
      });
      const skillsDoc = await tx.doc(PinnedSkillsDoc, conversation.id);
      skillsDoc.recommendedSkills = [...route.recommendedSkills];
      if (revokedSourceRefs) {
        const scopeDoc = await tx.doc(MemoryScopeDoc, conversation.id);
        if (scopeDoc.enabled) {
          scopeDoc.revokedSourceRefs = revokedSourceRefs.map((ref) => ({
            sourceId: ref.sourceId,
            versionId: ref.versionId,
          }));
        }
      }
      return id;
    }, ctx);

    return {submissionId, route};
  }

  private async waitForSubmission(
    conversation: Conversation,
    submission: Awaited<ReturnType<Conversation['submit']>>,
    route: RouteDecision | undefined,
    signal: AbortSignal,
  ) {
    const ctx = toChordContext(signal);
    const settled = await submission.wait(ctx);
    if (settled.status !== 'done') {
      const detail =
        'detail' in settled && typeof settled.detail === 'string'
          ? `: ${settled.detail}`
          : '';
      throw new Error(`智能体未完成回答 (${settled.reason}${detail})`);
    }
    if (settled.type !== 'input' && settled.type !== 'continue') {
      throw new Error('提交未产生模型回答');
    }
    const answerEntry = await conversation.commit(
      (tx) => tx.entry(AssistantEntry, settled.answer),
      ctx,
    );
    const msg = answerEntry?.model?.[0];
    const text =
      msg && msg.role === 'assistant' ? contentText(msg.content) : '';
    if (!text.trim()) {
      throw new Error('模型返回了空回复');
    }
    const harness = this.harnessService.getHarness();
    const [live, usage] = await Promise.all([
      harness.snapshot(LiveDoc, conversation.id, ctx),
      harness.snapshot(UsageDoc, conversation.id, ctx),
    ]);
    return {
      conversationId: Number(conversation.id),
      submissionId: Number(submission.id),
      status: 'done' as const,
      text,
      turns: Math.max(1, live?.run?.turns ?? 1),
      ...(route ? {route} : {}),
      ...(usage ? {usage} : {}),
    };
  }
}
