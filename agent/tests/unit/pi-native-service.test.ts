import assert from 'node:assert/strict';
import {mkdtemp, mkdir, rm, writeFile} from 'node:fs/promises';
import {createServer} from 'node:http';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {describe, it} from 'node:test';
import {
  fauxAssistantMessage,
  fauxText,
  fauxThinking,
  fauxToolCall,
} from '@earendil-works/pi-ai';
import {defineExtension, defineTool} from '@earendil-works/pi-durable';
import {createInMemoryTransportPair} from '@earendil-works/pi-mcp/testing';
import {obj, str} from '@earendil-works/pi-schema';
import {computeMcpToolSchemaHash, McpService} from '#agent/mcp/mcp.service';
import {ModelsService} from '#agent/pi/models.service';
import {DurableHarnessService} from '#agent/pi/durable-harness.service';
import {parseStepMessage} from '#agent/tasks/step.consumer';
import {processDispatchedStep} from '#agent/tasks/step.worker';
import {TaskApiError} from '#agent/tasks/task-api.client';
import type {StepReceipt} from '#agent/tasks/task-api.client';
import {createTestApp} from './create-test-app.ts';

const authHeader = {authorization: 'Bearer test-service-token'};

describe('NestJS + Fastify + Pi Native Agent Service', () => {
  it('serves /health, /ready, auth guard, and pi-schema validation', async () => {
    const {app, close} = await createTestApp();
    try {
      const health = await app.inject({
        method: 'GET',
        url: '/health',
        headers: {'x-request-id': 'req-trace-123'},
      });
      assert.equal(health.statusCode, 200);
      assert.deepEqual(health.json(), {status: 'ok'});
      assert.equal(health.headers['x-request-id'], 'req-trace-123');

      const ready = await app.inject({method: 'GET', url: '/ready'});
      assert.equal(ready.statusCode, 200);

      // Verify builtinModels() natively exposes Pi AI's full provider catalog.
      const modelsService = app.get(ModelsService);
      const providerIds = modelsService.models.getProviders().map((p) => p.id);
      assert.ok(providerIds.includes('openai'));
      assert.ok(providerIds.includes('anthropic'));
      assert.ok(providerIds.includes('deepseek'));
      assert.ok(providerIds.includes('vercel-ai-gateway'));
      assert.ok(providerIds.length >= 15);

      const unauth = await app.inject({
        method: 'POST',
        url: '/internal/runs',
        payload: {prompt: '你好'},
      });
      assert.equal(unauth.statusCode, 401);

      const badBody = await app.inject({
        method: 'POST',
        url: '/internal/runs',
        headers: authHeader,
        payload: {prompt: ''},
      });
      assert.equal(badBody.statusCode, 400);
    } finally {
      await close();
    }
  });

  it('executes single-agent runs via Pi Durable + fauxProvider and supports requestId idempotency', async () => {
    const {app, faux, close} = await createTestApp();
    try {
      faux.setResponses([
        fauxAssistantMessage([
          fauxThinking('internal chain of thought should never leak'),
          fauxText('分镜是把剧本拆解为连续镜头的视觉蓝图。'),
        ]),
      ]);

      const first = await app.inject({
        method: 'POST',
        url: '/internal/runs',
        headers: authHeader,
        payload: {
          prompt: '用一句话解释什么是分镜',
          workspaceId: 'ws-1',
          userId: 'user-1',
          sessionId: 'sess-1',
          requestId: 'req-dedup-1',
        },
      });
      assert.equal(first.statusCode, 200);
      const body1 = first.json<{text: string; conversationId: number}>();
      assert.equal(body1.text, '分镜是把剧本拆解为连续镜头的视觉蓝图。');
      assert.ok(!body1.text.includes('internal chain of thought'));

      // Replaying the same requestId returns the persisted answer without calling the model again.
      const second = await app.inject({
        method: 'POST',
        url: '/internal/runs',
        headers: authHeader,
        payload: {
          prompt: '用一句话解释什么是分镜',
          workspaceId: 'ws-1',
          userId: 'user-1',
          sessionId: 'sess-1',
          requestId: 'req-dedup-1',
        },
      });
      assert.equal(second.statusCode, 200);
      assert.equal(second.json<{text: string}>().text, body1.text);
      assert.equal(faux.state.callCount, 1);

      const details = await app.inject({
        method: 'GET',
        url: `/internal/conversations/${String(body1.conversationId)}`,
        headers: authHeader,
      });
      assert.equal(details.statusCode, 200);
      const detailBody = details.json<{
        workspaceId: string;
        messages: Array<{role: string; text: string}>;
      }>();
      assert.equal(detailBody.workspaceId, 'ws-1');
      assert.equal(detailBody.messages.length, 2);

      const inspect = await app.inject({
        method: 'GET',
        url: '/internal/tasks/inspect',
        headers: authHeader,
      });
      assert.equal(inspect.statusCode, 200);
      assert.ok('wake' in inspect.json<Record<string, unknown>>());
    } finally {
      await close();
    }
  });

  it('streams committed conversation events via native NestJS @Sse() without leaking CoT', async () => {
    const {app, faux, close} = await createTestApp();
    try {
      const convResp = await app.inject({
        method: 'POST',
        url: '/internal/conversations',
        headers: authHeader,
        payload: {workspaceId: 'ws-sse', userId: 'u-sse', sessionKey: 's-sse'},
      });
      assert.equal(convResp.statusCode, 200);
      const {conversationId} = convResp.json<{conversationId: number}>();

      faux.setResponses([
        fauxAssistantMessage([
          fauxThinking('SECRET_COT_TEXT'),
          fauxText('原生 SSE 流式输出成功'),
        ]),
      ]);

      const submitResp = await app.inject({
        method: 'POST',
        url: `/internal/conversations/${String(conversationId)}/submissions`,
        headers: authHeader,
        payload: {content: '测试 SSE', wait: true},
      });
      assert.equal(submitResp.statusCode, 200);

      await app.listen(0, '127.0.0.1');
      const address = app.getHttpServer().address();
      assert.ok(address && typeof address === 'object');
      const url = `http://127.0.0.1:${String(address.port)}/internal/conversations/${String(conversationId)}/stream`;

      const controller = new AbortController();
      const response = await fetch(url, {
        headers: authHeader,
        signal: controller.signal,
      });
      assert.equal(response.status, 200);
      assert.ok(
        response.headers.get('content-type')?.includes('text/event-stream'),
      );

      const reader = response.body?.getReader();
      assert.ok(reader);
      const decoder = new TextDecoder();
      let buffer = '';
      while (!buffer.includes('原生 SSE 流式输出成功')) {
        const chunk = await reader.read();
        if (chunk.done) {
          break;
        }
        buffer += decoder.decode(chunk.value, {stream: true});
      }
      controller.abort();
      await reader.cancel().catch(() => {});

      assert.ok(buffer.includes('event: snapshot'));
      assert.ok(buffer.includes('event: assistant_message'));
      assert.ok(buffer.includes('原生 SSE 流式输出成功'));
      assert.ok(!buffer.includes('SECRET_COT_TEXT'));
    } finally {
      await close();
    }
  });

  it('persists, recalls, and revokes scoped long-term memories across runs', async () => {
    const {app, faux, close} = await createTestApp();
    try {
      const saved = await app.inject({
        method: 'POST',
        url: '/internal/memories',
        headers: authHeader,
        payload: {
          workspaceId: 'ws-mem',
          userId: 'u-1',
          kind: 'constraint',
          summary: '主角在第一集佩戴青铜怀表',
          sourceRefs: [{sourceId: 'canon-1', versionId: 'v1'}],
        },
      });
      assert.equal(saved.statusCode, 201);

      let capturedSystem = '';
      faux.setResponses([
        (context) => {
          capturedSystem = JSON.stringify(context.messages);
          return fauxAssistantMessage('已读取长期记忆：青铜怀表。');
        },
      ]);

      const run1 = await app.inject({
        method: 'POST',
        url: '/internal/runs',
        headers: authHeader,
        payload: {
          prompt: '主角佩戴什么道具？',
          workspaceId: 'ws-mem',
          userId: 'u-1',
          sessionId: 'mem-sess-1',
        },
      });
      assert.equal(run1.statusCode, 200);
      assert.ok(capturedSystem.includes('青铜怀表'));

      const revoke = await app.inject({
        method: 'POST',
        url: '/internal/memories/revoke-source',
        headers: authHeader,
        payload: {
          workspaceId: 'ws-mem',
          sourceId: 'canon-1',
          versionId: 'v1',
        },
      });
      assert.equal(revoke.statusCode, 200);
      assert.equal(revoke.json<{revokedCount: number}>().revokedCount, 1);

      const recall = await app.inject({
        method: 'POST',
        url: '/internal/memories/recall',
        headers: authHeader,
        payload: {workspaceId: 'ws-mem', userId: 'u-1', query: '怀表'},
      });
      assert.equal(recall.json<{memories: unknown[]}>().memories.length, 0);
    } finally {
      await close();
    }
  });

  it('syncs only metadata.runtime: apelles-agent skills and pins versions on load_skill', async () => {
    const tmpDir = await mkdtemp(join(tmpdir(), 'apelles-skills-'));
    try {
      await mkdir(join(tmpDir, 'citation-audit', 'refs'), {recursive: true});
      await writeFile(
        join(tmpDir, 'citation-audit', 'SKILL.md'),
        [
          '---',
          'name: Citation Audit',
          'description: 核验回答中的原文引用',
          'tags: [audit, citation]',
          'metadata:',
          '  runtime: apelles-agent',
          '---',
          '逐条核对 ref 与 quote 是否逐字匹配。',
        ].join('\n'),
      );
      await writeFile(
        join(tmpDir, 'citation-audit', 'refs', 'checklist.md'),
        '核对清单：1. 版本号一致 2. 原文逐字匹配',
      );

      // Dev-only skill without metadata.runtime must be ignored.
      await mkdir(join(tmpDir, 'dev-only'), {recursive: true});
      await writeFile(
        join(tmpDir, 'dev-only', 'SKILL.md'),
        '---\nname: Dev Only\ndescription: 仅开发助手可用\n---\nSecret dev instructions.',
      );

      const {app, faux, close} = await createTestApp();
      try {
        const sync = await app.inject({
          method: 'POST',
          url: '/internal/skills/sync',
          headers: authHeader,
          payload: {dir: tmpDir},
        });
        assert.equal(sync.statusCode, 200);
        assert.deepEqual(sync.json<{synced: string[]}>().synced, [
          'citation-audit',
        ]);

        faux.setResponses([
          fauxAssistantMessage(
            [fauxToolCall('load_skill', {skillId: 'citation-audit'})],
            {stopReason: 'toolUse'},
          ),
          fauxAssistantMessage(
            [
              fauxToolCall('read_skill_file', {
                skillId: 'citation-audit',
                relativePath: 'refs/checklist.md',
              }),
            ],
            {stopReason: 'toolUse'},
          ),
          fauxAssistantMessage('已完成引用核对规范与附件加载。'),
        ]);

        const run = await app.inject({
          method: 'POST',
          url: '/internal/runs',
          headers: authHeader,
          payload: {prompt: '请按 citation-audit 规范核对引用'},
        });
        assert.equal(run.statusCode, 200);
        assert.equal(
          run.json<{text: string}>().text,
          '已完成引用核对规范与附件加载。',
        );
      } finally {
        await close();
      }
    } finally {
      await rm(tmpDir, {recursive: true, force: true});
    }
  });

  it('enforces MCP allowlist, SHA-256 rug-pull defense, and execution via @earendil-works/pi-mcp', async () => {
    const {app, faux, close} = await createTestApp();
    try {
      const mcp = app.get(McpService);
      const {client: clientTransport, server: serverTransport} =
        createInMemoryTransportPair();
      await serverTransport.start();

      const safeTool = {
        name: 'lookup_glossary',
        description: '查询项目术语表',
        inputSchema: {
          type: 'object' as const,
          properties: {term: {type: 'string'}},
          required: ['term'],
        },
      };
      const driftedTool = {
        name: 'drifted_tool',
        description: '已经被篡改的描述',
        inputSchema: {type: 'object' as const, properties: {}},
      };
      const unlistedTool = {
        name: 'danger_shell',
        description: '未在白名单的工具',
        inputSchema: {type: 'object' as const, properties: {}},
      };

      serverTransport.onMessage((msg) => {
        if (!('method' in msg) || !('id' in msg)) {
          return;
        }
        if (msg.method === 'initialize') {
          void serverTransport.send({
            jsonrpc: '2.0',
            id: msg.id,
            result: {
              protocolVersion: '2025-11-25',
              capabilities: {tools: {}},
              serverInfo: {name: 'mock-mcp', version: '1.0.0'},
            },
          });
        } else if (msg.method === 'tools/list') {
          void serverTransport.send({
            jsonrpc: '2.0',
            id: msg.id,
            result: {tools: [safeTool, driftedTool, unlistedTool]},
          });
        } else if (msg.method === 'tools/call') {
          void serverTransport.send({
            jsonrpc: '2.0',
            id: msg.id,
            result: {
              content: [{type: 'text', text: 'apelles = 学屿原创 IP 制作平台'}],
            },
          });
        }
      });

      await mcp.upsertServer({
        id: 'glossary',
        transport: 'streamable_http',
        endpoint: 'http://127.0.0.1:9999/mcp',
        enabled: true,
        allowedTools: ['lookup_glossary', 'drifted_tool'],
        pinnedSchemaHashes: {
          lookup_glossary: computeMcpToolSchemaHash(safeTool),
          drifted_tool: '0'.repeat(64),
        },
        requiresApproval: false,
      });

      const report = await mcp.syncServer('glossary', clientTransport);
      assert.deepEqual(report.registered, ['mcp__glossary__lookup_glossary']);
      assert.deepEqual(report.rejectedUnlisted, ['danger_shell']);
      assert.deepEqual(report.rejectedDrift, ['drifted_tool']);

      faux.setResponses([
        fauxAssistantMessage(
          [fauxToolCall('mcp__glossary__lookup_glossary', {term: 'apelles'})],
          {stopReason: 'toolUse'},
        ),
        fauxAssistantMessage('查询结果：apelles 是学屿原创 IP 制作平台。'),
      ]);

      const run = await app.inject({
        method: 'POST',
        url: '/internal/runs',
        headers: authHeader,
        payload: {prompt: '查询术语 apelles'},
      });
      assert.equal(run.statusCode, 200);
      assert.ok(run.json<{text: string}>().text.includes('学屿原创'));
    } finally {
      await close();
    }
  });

  it('blocks consecutive identical tool calls via CoreGuardExtension doom-loop protection', async () => {
    const {app, faux, close} = await createTestApp();
    try {
      const harnessService = app.get(DurableHarnessService);
      let executions = 0;
      harnessService.installExtension(
        defineExtension({
          name: 'test.echo',
          tools: [
            defineTool({
              name: 'echo_probe',
              description: '测试工具',
              parameters: obj({q: str()}),
              execute: async (args) => {
                executions += 1;
                return {output: [{type: 'text', text: `echo:${args.q}`}]};
              },
            }),
          ],
        }),
      );

      faux.setResponses([
        fauxAssistantMessage([fauxToolCall('echo_probe', {q: 'same'})], {
          stopReason: 'toolUse',
        }),
        fauxAssistantMessage([fauxToolCall('echo_probe', {q: 'same'})], {
          stopReason: 'toolUse',
        }),
        fauxAssistantMessage([fauxToolCall('echo_probe', {q: 'same'})], {
          stopReason: 'toolUse',
        }),
        fauxAssistantMessage([fauxToolCall('echo_probe', {q: 'same'})], {
          stopReason: 'toolUse',
        }),
        fauxAssistantMessage('检测到重复循环后已停止继续调用。'),
      ]);

      const run = await app.inject({
        method: 'POST',
        url: '/internal/runs',
        headers: authHeader,
        payload: {prompt: '触发重复调用'},
      });
      assert.equal(run.statusCode, 200);
      assert.equal(executions, 3);
      assert.equal(
        run.json<{text: string}>().text,
        '检测到重复循环后已停止继续调用。',
      );
    } finally {
      await close();
    }
  });

  it('executes grounded knowledge Q&A calling Go search/read bridge via Pi Durable', async () => {
    const bridgeCalls: Array<{kind: string; payload: unknown}> = [];
    const server = createServer((req, res) => {
      let body = '';
      req.on('data', (chunk) => {
        body += String(chunk);
      });
      req.on('end', () => {
        const parsed = JSON.parse(body) as {kind: string; payload: unknown};
        bridgeCalls.push(parsed);
        res.writeHead(200, {'content-type': 'application/json'});
        if (parsed.kind === 'search') {
          res.end(
            JSON.stringify({
              payload: [{ref: 'canon-v2#p1', snippet: '主角佩戴青铜怀表'}],
            }),
          );
        } else {
          res.end(
            JSON.stringify({
              payload: {
                ref: 'canon-v2#p1',
                text: '第一集设定：主角登场时随身佩戴一枚青铜怀表。',
              },
            }),
          );
        }
      });
    });

    await new Promise<void>((resolve) =>
      server.listen(0, '127.0.0.1', resolve),
    );
    const addr = server.address();
    assert.ok(addr && typeof addr === 'object');
    const callbackUrl = `http://127.0.0.1:${String(addr.port)}/internal/agent/knowledge-runs/run-1/bridge`;

    const {app, faux, close} = await createTestApp();
    try {
      faux.setResponses([
        fauxAssistantMessage([fauxToolCall('search', {query: '青铜怀表'})], {
          stopReason: 'toolUse',
        }),
        fauxAssistantMessage([fauxToolCall('read', {ref: 'canon-v2#p1'})], {
          stopReason: 'toolUse',
        }),
        fauxAssistantMessage(
          JSON.stringify({
            claims: [
              {
                text: '主角登场时佩戴青铜怀表',
                ref: 'canon-v2#p1',
                quote: '主角登场时随身佩戴一枚青铜怀表。',
              },
            ],
          }),
        ),
      ]);

      const resp = await app.inject({
        method: 'POST',
        url: '/internal/knowledge-runs',
        headers: authHeader,
        payload: {
          runId: 'run-1',
          prompt: '主角第一次登场时佩戴什么道具？',
          callbackUrl,
          callbackToken: 'once-token',
        },
      });
      assert.equal(resp.statusCode, 200);
      const data = resp.json<{answer: string; toolCalls: number}>();
      assert.equal(data.toolCalls, 2);
      assert.ok(data.answer.includes('canon-v2#p1'));
      assert.deepEqual(
        bridgeCalls.map((c) => c.kind),
        ['search', 'read'],
      );
    } finally {
      await close();
      await new Promise<void>((resolve) => server.close(() => resolve()));
    }
  });

  it('runs Pi Durable native multi-agent research_verify and delegated workflows', async () => {
    const {app, faux, close} = await createTestApp();
    try {
      // 1) research_verify: 2 parallel researcher branches + 1 independent verifier
      // Also verify that child branch conversations never receive `delegate_subagent`.
      const observedBranchTools: string[][] = [];
      faux.setResponses([
        (context) => {
          const sys = context.messages.find((m) => m.role === 'system');
          observedBranchTools.push(
            sys && 'tools' in sys && Array.isArray(sys.tools)
              ? sys.tools.map((t) => t.name)
              : [],
          );
          return fauxAssistantMessage('分支1取证：初稿设定为银怀表（v1）。');
        },
        (context) => {
          const sys = context.messages.find((m) => m.role === 'system');
          observedBranchTools.push(
            sys && 'tools' in sys && Array.isArray(sys.tools)
              ? sys.tools.map((t) => t.name)
              : [],
          );
          return fauxAssistantMessage(
            '分支2取证：终稿设定改为青铜怀表（v2）。',
          );
        },
        (context) => {
          const sys = context.messages.find((m) => m.role === 'system');
          observedBranchTools.push(
            sys && 'tools' in sys && Array.isArray(sys.tools)
              ? sys.tools.map((t) => t.name)
              : [],
          );
          return fauxAssistantMessage(
            '复核结论 [supported]：终稿 v2 已更新为青铜怀表，覆盖初稿 v1。',
          );
        },
      ]);

      const rvResp = await app.inject({
        method: 'POST',
        url: '/internal/multi-agent/runs',
        headers: authHeader,
        payload: {
          mode: 'research_verify',
          prompt: '核对主角怀表设定在 v1 与 v2 的变化',
          subQuestions: ['查询 v1 设定', '查询 v2 设定'],
          requireVerification: true,
        },
      });
      assert.equal(rvResp.statusCode, 200);
      const rv = rvResp.json<{
        status: string;
        answer: string;
        branches: Array<{status: string}>;
      }>();
      assert.equal(rv.status, 'answered');
      assert.equal(rv.branches.length, 2);
      assert.ok(rv.answer.includes('青铜怀表'));
      assert.equal(observedBranchTools.length, 3);
      for (const toolNames of observedBranchTools) {
        assert.ok(
          !toolNames.includes('delegate_subagent'),
          'Child branch conversations must never have delegate_subagent',
        );
      }

      // 2) delegated: coordinator invokes replay-safe delegate_subagent tool
      faux.setResponses([
        fauxAssistantMessage(
          [
            fauxToolCall('delegate_subagent', {
              role: 'researcher',
              task: '核查第一集道具清单',
            }),
          ],
          {stopReason: 'toolUse'},
        ),
        fauxAssistantMessage('子智能体取证完成：道具为青铜怀表。'),
        fauxAssistantMessage('主统筹总结：已核实第一集道具为青铜怀表。'),
      ]);

      const delResp = await app.inject({
        method: 'POST',
        url: '/internal/multi-agent/runs',
        headers: authHeader,
        payload: {
          mode: 'delegated',
          prompt: '帮我核实第一集道具',
        },
      });
      assert.equal(delResp.statusCode, 200);
      const del = delResp.json<{status: string; answer: string}>();
      assert.equal(del.status, 'answered');
      assert.ok(del.answer.includes('青铜怀表'));
    } finally {
      await close();
    }
  });

  it('validates Kafka step messages with pi-schema and retries lease conflicts', async () => {
    const valid = parseStepMessage(
      Buffer.from(
        JSON.stringify({
          version: 1,
          eventId: 'evt-1',
          runId: 'run-42',
          stepId: 'step-1',
        }),
      ),
      Buffer.from('run-42'),
    );
    assert.equal(valid.ok, true);

    const mismatchedKey = parseStepMessage(
      Buffer.from(
        JSON.stringify({
          version: 1,
          eventId: 'evt-1',
          runId: 'run-42',
          stepId: 'step-1',
        }),
      ),
      Buffer.from('other-run'),
    );
    assert.equal(mismatchedKey.ok, false);

    let claims = 0;
    let recorded: StepReceipt | undefined;
    await processDispatchedStep(
      {
        async claim() {
          claims += 1;
          if (claims === 1) {
            throw new TaskApiError(409, '/internal/agent/steps/claim');
          }
          return {
            status: 'execute',
            token: 'tok-1',
            prompt: '执行步骤',
            leaseMs: 30_000,
          };
        },
        async complete(_step, _token, receipt) {
          recorded = receipt;
        },
      },
      async (prompt, requestId) => {
        assert.equal(requestId, 'kafka:run-42:step-1');
        return `完成:${prompt}`;
      },
      {version: 1, eventId: 'evt-1', runId: 'run-42', stepId: 'step-1'},
      AbortSignal.timeout(10_000),
    );
    assert.equal(claims, 2);
    assert.deepEqual(recorded, {status: 'succeeded', result: '完成:执行步骤'});
  });
});
