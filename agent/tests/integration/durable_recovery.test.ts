import assert from 'node:assert/strict';
import {describe, it} from 'node:test';
import {fauxAssistantMessage, fauxToolCall} from '@earendil-works/pi-ai';
import {defineExtension, defineTool, LiveDoc} from '@earendil-works/pi-durable';
import type {ConversationId} from '@earendil-works/pi-durable';
import {obj, str} from '@earendil-works/pi-schema';
import {PrismaPg} from '@prisma/adapter-pg';
import pg from 'pg';
import {defaultDatabaseUrl} from '#agent/core/config/agent.config';
import {PrismaClient} from '#agent/generated/prisma/client';
import {
  DurableHarnessService,
  toChordContext,
} from '#agent/pi/durable-harness.service';
import {resolvePgSchema} from '#agent/prisma/prisma.service';
import {createTestApp} from '../unit/create-test-app.ts';

const authHeader = {authorization: 'Bearer test-service-token'};
const databaseUrl =
  process.env.AGENT_DATABASE_URL?.trim() || defaultDatabaseUrl;

async function cleanAgentSchema(): Promise<void> {
  const schema = resolvePgSchema(databaseUrl);
  const pool = new pg.Pool({connectionString: databaseUrl, max: 2});
  const adapter = new PrismaPg(pool, {schema});
  const prisma = new PrismaClient({adapter});
  await prisma.$connect();
  await prisma.$transaction([
    prisma.agentRunSkillPin.deleteMany(),
    prisma.agentSkillFile.deleteMany(),
    prisma.agentSkillVersion.deleteMany(),
    prisma.agentSkill.deleteMany(),
    prisma.agentMcpServer.deleteMany(),
    prisma.agentMemory.deleteMany(),
    prisma.durableDocumentRevision.deleteMany(),
    prisma.durableDocument.deleteMany(),
    prisma.durableSubmission.deleteMany(),
    prisma.durableTask.deleteMany(),
    prisma.durableEntry.deleteMany(),
    prisma.agentConversationMeta.deleteMany(),
    prisma.durableConversation.deleteMany(),
    prisma.durableRecordId.deleteMany(),
    prisma.durableMetadata.deleteMany(),
  ]);
  await prisma.$disconnect();
  await pool.end();
}

describe('Prisma + Pi Durable end-to-end persistence, restart recovery, and HITL signal wake', () => {
  it(
    'persists conversation transcript, memory, and parked HITL approval across full process restart',
    {timeout: 30_000},
    async () => {
      await cleanAgentSchema();

      const publishTool = defineTool({
        name: 'publish_release',
        description: '发布作品版本（高风险，需人工审批）',
        parameters: obj({workId: str()}),
        replay: 'safe',
        execute: async (args) => ({
          output: [{type: 'text', text: `已发布作品 ${args.workId}`}],
        }),
      });
      const publishExtension = defineExtension({
        name: 'test.publish',
        tools: [publishTool],
      });

      let conversationId = 0;
      let parkedTaskId = 0;

      // ---- Process 1: Start conversation, save memory, trigger high-risk tool -> parks on ApprovalSignal ----
      const proc1 = await createTestApp({
        AGENT_STORAGE_MODE: 'prisma',
        AGENT_DATABASE_URL: databaseUrl,
      });
      try {
        const harnessSvc1 = proc1.app.get(DurableHarnessService);
        harnessSvc1.installExtension(publishExtension);
        harnessSvc1.setToolApprovalRequired('publish_release', true);

        const memResp = await proc1.app.inject({
          method: 'POST',
          url: '/internal/memories',
          headers: authHeader,
          payload: {
            workspaceId: 'ws-persist',
            userId: 'u-persist',
            kind: 'decision',
            summary: '正式发布前必须人工审批',
          },
        });
        assert.equal(memResp.statusCode, 201);

        const convResp = await proc1.app.inject({
          method: 'POST',
          url: '/internal/conversations',
          headers: authHeader,
          payload: {
            workspaceId: 'ws-persist',
            userId: 'u-persist',
            sessionKey: 'release-session',
          },
        });
        assert.equal(convResp.statusCode, 200);
        conversationId = convResp.json<{conversationId: number}>()
          .conversationId;

        proc1.faux.setResponses([
          fauxAssistantMessage(
            [fauxToolCall('publish_release', {workId: 'work-001'})],
            {stopReason: 'toolUse'},
          ),
        ]);

        const subResp = await proc1.app.inject({
          method: 'POST',
          url: `/internal/conversations/${String(conversationId)}/submissions`,
          headers: authHeader,
          payload: {
            content: '请发布作品 work-001',
            requestId: 'release-req-1',
            wait: false,
          },
        });
        assert.equal(subResp.statusCode, 200);

        // Wait until the tool task parks in `sleeping` status awaiting human approval.
        const harness1 = harnessSvc1.getHarness();
        const deadline = Date.now() + 8000;
        while (Date.now() < deadline) {
          const live = await harness1.snapshot(
            LiveDoc,
            conversationId as unknown as ConversationId,
            toChordContext(),
          );
          const slot = live?.tools?.find(
            (s) => s.name === 'publish_release' && s.status === 'sleeping',
          );
          if (slot?.taskId !== undefined) {
            parkedTaskId = Number(slot.taskId);
            break;
          }
          await new Promise((resolve) => setTimeout(resolve, 40));
        }
        assert.ok(
          parkedTaskId > 0,
          'Expected publish_release tool task to park in sleeping state',
        );
      } finally {
        // Simulate complete process shutdown while awaiting HITL approval.
        await proc1.close();
      }

      // ---- Process 2: Fresh NestJS + Fastify + Prisma + Harness boots from PostgreSQL ----
      const proc2 = await createTestApp({
        AGENT_STORAGE_MODE: 'prisma',
        AGENT_DATABASE_URL: databaseUrl,
      });
      try {
        const harnessSvc2 = proc2.app.get(DurableHarnessService);
        harnessSvc2.installExtension(publishExtension);
        harnessSvc2.setToolApprovalRequired('publish_release', true);

        // Same workspace/user/sessionKey resolves to the exact persisted conversationId!
        const reResolved = await proc2.app.inject({
          method: 'POST',
          url: '/internal/conversations',
          headers: authHeader,
          payload: {
            workspaceId: 'ws-persist',
            userId: 'u-persist',
            sessionKey: 'release-session',
          },
        });
        assert.equal(
          reResolved.json<{conversationId: number}>().conversationId,
          conversationId,
        );

        // Persisted long-term memory survived process restart.
        const memRecall = await proc2.app.inject({
          method: 'POST',
          url: '/internal/memories/recall',
          headers: authHeader,
          payload: {
            workspaceId: 'ws-persist',
            userId: 'u-persist',
            query: '审批',
          },
        });
        assert.equal(
          memRecall.json<{memories: unknown[]}>().memories.length,
          1,
        );

        // Queue final response for after the parked tool wakes and executes.
        proc2.faux.setResponses([
          fauxAssistantMessage('审批通过，作品 work-001 已完成发布。'),
        ]);

        // Deliver HITL approval signal to the parked task recovered from PostgreSQL!
        const signalResp = await proc2.app.inject({
          method: 'POST',
          url: `/internal/signals/${String(parkedTaskId)}`,
          headers: authHeader,
          payload: {
            toolName: 'publish_release',
            args: {workId: 'work-001'},
            allow: true,
            reason: '负责人已核准',
          },
        });
        assert.equal(signalResp.statusCode, 200);
        assert.equal(signalResp.json<{result: string}>().result, 'delivered');

        // Re-submitting with the same requestId awaits the recovered submission!
        const settled = await proc2.app.inject({
          method: 'POST',
          url: `/internal/conversations/${String(conversationId)}/submissions`,
          headers: authHeader,
          payload: {
            content: '请发布作品 work-001',
            requestId: 'release-req-1',
            wait: true,
          },
        });
        assert.equal(settled.statusCode, 200);
        assert.equal(
          settled.json<{text: string}>().text,
          '审批通过，作品 work-001 已完成发布。',
        );
      } finally {
        await proc2.close();
      }
    },
  );
});
