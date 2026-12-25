import {BadRequestException, Inject, Injectable} from '@nestjs/common';
import type {OnModuleInit} from '@nestjs/common';
import {contentText} from '@earendil-works/pi-ai/utils/text';
import {
  AssistantEntry,
  LiveDoc,
  ToolResultEntry,
  UsageDoc,
} from '@earendil-works/pi-durable';
import type {UsageState} from '@earendil-works/pi-durable';
import {agentConfig} from '../core/config/agent.config.js';
import type {AgentConfig} from '../core/config/agent.config.js';
import {ShutdownService} from '../core/lifecycle/shutdown.service.js';
import {
  DurableHarnessService,
  toChordContext,
} from '../pi/durable-harness.service.js';
import {ModelsService} from '../pi/models.service.js';
import {createKnowledgeBridgeClient} from './knowledge-bridge.client.js';
import type {KnowledgeBridgeClient} from './knowledge-bridge.client.js';
import {createKnowledgeExtension} from './knowledge.extension.js';

export interface KnowledgeRunInput {
  readonly runId: string;
  readonly prompt: string;
  readonly callbackUrl: string;
  readonly callbackToken: string;
}

export interface KnowledgeRunOutcome {
  readonly answer: string;
  readonly turns: number;
  readonly toolCalls: number;
  readonly usage?: UsageState;
}

/**
 * Executes grounded knowledge Q&A runs in isolated Pi Durable conversations:
 * - Go owns workspace authorization and Milvus search/read via the one-time callback bridge.
 * - Pi Native `Models` executes LLM inference directly and returns exact `UsageDoc` totals.
 */
@Injectable()
export class KnowledgeRunsService implements OnModuleInit {
  private readonly activeBridges = new Map<number, KnowledgeBridgeClient>();
  private readonly knowledgeExtension;

  constructor(
    @Inject(agentConfig.KEY) private readonly config: AgentConfig,
    private readonly harnessService: DurableHarnessService,
    private readonly modelsService: ModelsService,
    private readonly shutdown: ShutdownService,
  ) {
    this.knowledgeExtension = createKnowledgeExtension({
      getBridge: (conversationId) => this.activeBridges.get(conversationId),
    });
  }

  onModuleInit(): void {
    this.harnessService.installExtension(this.knowledgeExtension);
  }

  async run(
    input: KnowledgeRunInput,
    signal: AbortSignal,
  ): Promise<KnowledgeRunOutcome> {
    let callbackUrl: URL;
    try {
      callbackUrl = new URL(input.callbackUrl);
    } catch {
      throw new BadRequestException({error: 'callbackUrl 格式无效'});
    }
    if (callbackUrl.protocol !== 'http:' && callbackUrl.protocol !== 'https:') {
      throw new BadRequestException({error: 'callbackUrl 仅支持 http/https'});
    }
    if (
      this.config.backendOrigin &&
      callbackUrl.origin !== this.config.backendOrigin.origin
    ) {
      throw new BadRequestException({error: '回调地址超出允许的后端来源'});
    }

    const model = this.modelsService.getDefaultModelRefOrThrow();
    this.modelsService.resolveModel(model);

    const effectiveSignal = AbortSignal.any([
      signal,
      this.shutdown.signal,
      AbortSignal.timeout(90_000),
    ]);
    const ctx = toChordContext(effectiveSignal);
    const harness = this.harnessService.getHarness();

    const conversation = await harness.createConversation(
      {
        ownership: {kind: 'ownerless'},
        agent: {
          model,
          maxTurns: 8,
          extensions: [this.knowledgeExtension],
        },
      },
      ctx,
    );

    const convId = Number(conversation.id);
    this.activeBridges.set(
      convId,
      createKnowledgeBridgeClient(callbackUrl, input.callbackToken),
    );
    try {
      const submission = await conversation.submit(
        {
          type: 'input',
          content: input.prompt,
          requestId: `knowledge:${input.runId}`,
        },
        ctx,
      );
      const settled = await submission.wait(ctx);
      if (settled.status !== 'done' || settled.type !== 'input') {
        throw new Error(
          `知识问答运行未完成 (${settled.status === 'unanswered' ? settled.reason : settled.status})`,
        );
      }

      const [answerEntry, allEntries, live, usage] = await Promise.all([
        conversation.commit(
          (tx) => tx.entry(AssistantEntry, settled.answer),
          ctx,
        ),
        conversation.entries({order: 'ascending'}, 200, undefined, ctx),
        harness.snapshot(LiveDoc, conversation.id, ctx),
        harness.snapshot(UsageDoc, conversation.id, ctx),
      ]);

      const msg = answerEntry?.model?.[0];
      const answer =
        msg && msg.role === 'assistant' ? contentText(msg.content) : '';
      if (!answer.trim()) {
        throw new Error('知识问答未返回有效答案');
      }
      const toolCalls = allEntries.items.filter((e) =>
        ToolResultEntry.is(e),
      ).length;

      return {
        answer,
        turns: Math.max(1, live?.run?.turns ?? 1),
        toolCalls,
        ...(usage ? {usage} : {}),
      };
    } finally {
      this.activeBridges.delete(convId);
    }
  }
}
