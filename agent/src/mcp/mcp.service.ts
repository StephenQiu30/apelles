import {createHash} from 'node:crypto';
import {Injectable, Logger, NotFoundException} from '@nestjs/common';
import type {OnModuleDestroy, OnModuleInit} from '@nestjs/common';
import {defineExtension, defineTool} from '@earendil-works/pi-durable';
import {
  createMcpToolName,
  limitMcpContent,
  McpClient,
  normalizeMcpInputSchema,
  StdioTransport,
  StreamableHttpTransport,
  toLlmContent,
} from '@earendil-works/pi-mcp';
import type {McpTransport, Tool as McpTool} from '@earendil-works/pi-mcp';
import type {McpTransportKind, Prisma} from '../generated/prisma/client.js';
import {DurableHarnessService} from '../pi/durable-harness.service.js';
import {PrismaService} from '../prisma/prisma.service.js';

const validServerId = /^[a-z0-9][a-z0-9_-]{0,63}$/;

export interface McpServerRecord {
  readonly id: string;
  readonly transport: McpTransportKind;
  readonly endpoint: string;
  readonly enabled: boolean;
  readonly allowedTools: string[];
  readonly pinnedSchemaHashes: Record<string, string>;
  readonly defaultRiskLevel: string;
  readonly requiresApproval: boolean;
  readonly timeoutMs: number;
}

export interface UpsertMcpServerInput {
  readonly id: string;
  readonly transport: McpTransportKind;
  readonly endpoint: string;
  readonly enabled?: boolean;
  readonly allowedTools: readonly string[];
  readonly pinnedSchemaHashes?: Readonly<Record<string, string>>;
  readonly defaultRiskLevel?: string;
  readonly requiresApproval?: boolean;
  readonly timeoutMs?: number;
}

export interface McpSyncReport {
  readonly serverId: string;
  readonly registered: string[];
  readonly rejectedUnlisted: string[];
  readonly rejectedDrift: string[];
}

function canonicalJson(value: unknown): string {
  if (value === null || typeof value !== 'object') {
    return JSON.stringify(value);
  }
  if (Array.isArray(value)) {
    return '[' + value.map((item) => canonicalJson(item)).join(',') + ']';
  }
  const entries = Object.entries(value as Record<string, unknown>).sort(
    ([a], [b]) => a.localeCompare(b),
  );
  return (
    '{' +
    entries
      .map(([k, v]) => `${JSON.stringify(k)}:${canonicalJson(v)}`)
      .join(',') +
    '}'
  );
}

/** Computes a deterministic SHA-256 fingerprint for rug-pull / schema-drift detection. */
export function computeMcpToolSchemaHash(tool: McpTool): string {
  return createHash('sha256')
    .update(
      canonicalJson({
        name: tool.name,
        description: tool.description ?? '',
        inputSchema: normalizeMcpInputSchema(tool.inputSchema),
      }),
      'utf8',
    )
    .digest('hex');
}

function parseHashRecord(raw: unknown): Record<string, string> {
  if (typeof raw !== 'object' || raw === null || Array.isArray(raw)) {
    return {};
  }
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(raw)) {
    if (typeof v === 'string') {
      out[k] = v;
    }
  }
  return out;
}

/**
 * Pure Prisma + `@earendil-works/pi-mcp` governed MCP Client service.
 * Auto-hydrates enabled servers from PostgreSQL on startup (best-effort per server),
 * enforces allowlists + SHA-256 schema pins, and hot-installs Pi Durable extensions.
 */
@Injectable()
export class McpService implements OnModuleInit, OnModuleDestroy {
  private readonly logger = new Logger(McpService.name);
  private readonly activeClients = new Map<string, McpClient>();
  private readonly registeredToolsByServer = new Map<string, string[]>();

  constructor(
    private readonly prisma: PrismaService,
    private readonly harness: DurableHarnessService,
  ) {}

  async onModuleInit(): Promise<void> {
    const servers = await this.prisma.agentMcpServer.findMany({
      where: {enabled: true},
      orderBy: {id: 'asc'},
      select: {id: true},
    });
    for (const server of servers) {
      try {
        const report = await this.syncServer(server.id);
        this.logger.log(
          `Auto-hydrated MCP server "${server.id}" (${report.registered.length} tools)`,
        );
      } catch (error) {
        this.logger.warn(
          `Skipping startup hydration for MCP server "${server.id}": ${error instanceof Error ? error.message : String(error)}`,
        );
      }
    }
  }

  async listServers(): Promise<McpServerRecord[]> {
    const rows = await this.prisma.agentMcpServer.findMany({
      orderBy: {id: 'asc'},
    });
    return rows.map((row) => ({
      id: row.id,
      transport: row.transport,
      endpoint: row.endpoint,
      enabled: row.enabled,
      allowedTools: [...row.allowedTools],
      pinnedSchemaHashes: parseHashRecord(row.pinnedSchemaHashes),
      defaultRiskLevel: row.defaultRiskLevel,
      requiresApproval: row.requiresApproval,
      timeoutMs: row.timeoutMs,
    }));
  }

  async upsertServer(input: UpsertMcpServerInput): Promise<McpServerRecord> {
    if (!validServerId.test(input.id)) {
      throw new Error(`非法的 MCP Server ID: ${input.id}`);
    }
    const record: McpServerRecord = {
      id: input.id,
      transport: input.transport,
      endpoint: input.endpoint,
      enabled: input.enabled ?? true,
      allowedTools: [...input.allowedTools],
      pinnedSchemaHashes: {...(input.pinnedSchemaHashes ?? {})},
      defaultRiskLevel: input.defaultRiskLevel ?? 'write_reversible',
      requiresApproval: input.requiresApproval ?? true,
      timeoutMs: input.timeoutMs ?? 15_000,
    };
    await this.prisma.agentMcpServer.upsert({
      where: {id: record.id},
      create: {
        id: record.id,
        transport: record.transport,
        endpoint: record.endpoint,
        enabled: record.enabled,
        allowedTools: record.allowedTools,
        pinnedSchemaHashes:
          record.pinnedSchemaHashes as unknown as Prisma.InputJsonValue,
        defaultRiskLevel: record.defaultRiskLevel,
        requiresApproval: record.requiresApproval,
        timeoutMs: record.timeoutMs,
      },
      update: {
        transport: record.transport,
        endpoint: record.endpoint,
        enabled: record.enabled,
        allowedTools: record.allowedTools,
        pinnedSchemaHashes:
          record.pinnedSchemaHashes as unknown as Prisma.InputJsonValue,
        defaultRiskLevel: record.defaultRiskLevel,
        requiresApproval: record.requiresApproval,
        timeoutMs: record.timeoutMs,
      },
    });
    return record;
  }

  async getServer(serverId: string): Promise<McpServerRecord | undefined> {
    const row = await this.prisma.agentMcpServer.findUnique({
      where: {id: serverId},
    });
    if (!row) {
      return undefined;
    }
    return {
      id: row.id,
      transport: row.transport,
      endpoint: row.endpoint,
      enabled: row.enabled,
      allowedTools: [...row.allowedTools],
      pinnedSchemaHashes: parseHashRecord(row.pinnedSchemaHashes),
      defaultRiskLevel: row.defaultRiskLevel,
      requiresApproval: row.requiresApproval,
      timeoutMs: row.timeoutMs,
    };
  }

  /**
   * Connects via official `@earendil-works/pi-mcp` `McpClient`, verifies allowlist &
   * SHA-256 schema pins, and installs the resulting Pi Durable extension.
   */
  async syncServer(
    serverId: string,
    transportOverride?: McpTransport,
  ): Promise<McpSyncReport> {
    const server = await this.getServer(serverId);
    if (!server) {
      throw new NotFoundException({error: `未找到 MCP Server: ${serverId}`});
    }
    if (!server.enabled) {
      return {
        serverId,
        registered: [],
        rejectedUnlisted: [],
        rejectedDrift: [],
      };
    }

    const previousClient = this.activeClients.get(serverId);
    if (previousClient) {
      await previousClient.close().catch(() => {});
      this.activeClients.delete(serverId);
    }

    const transport = transportOverride ?? this.createTransport(server);
    const client = new McpClient({
      name: 'apelles-agent',
      version: '0.2.0',
    });
    await client.connect(transport);
    this.activeClients.set(serverId, client);

    const remoteTools = await client.listTools();
    const allowed = new Set(server.allowedTools);
    const taken = new Set<string>();
    const registered: string[] = [];
    const rejectedUnlisted: string[] = [];
    const rejectedDrift: string[] = [];

    const durableTools = [];
    for (const remote of remoteTools) {
      if (!allowed.has(remote.name)) {
        rejectedUnlisted.push(remote.name);
        continue;
      }
      const expectedHash = server.pinnedSchemaHashes[remote.name];
      const actualHash = computeMcpToolSchemaHash(remote);
      if (expectedHash && expectedHash !== actualHash) {
        this.logger.warn(
          `Blocked MCP tool ${serverId}/${remote.name} due to schema drift`,
        );
        rejectedDrift.push(remote.name);
        continue;
      }

      const namespacedName = createMcpToolName(serverId, remote.name, (n) =>
        taken.has(n),
      );
      taken.add(namespacedName);

      const inputSchema = normalizeMcpInputSchema(remote.inputSchema);
      const durableTool = defineTool({
        name: namespacedName,
        description: `[MCP:${serverId}] ${remote.description ?? remote.name}`,
        parameters: inputSchema,
        execute: async (args, _api, context) => {
          const callResult = await client.callTool(
            remote.name,
            (args ?? {}) as Record<string, unknown>,
            {
              ...(context.abortSignal ? {signal: context.abortSignal} : {}),
              timeoutMs: server.timeoutMs,
            },
          );
          const llmContent = toLlmContent(callResult);
          const limited = await limitMcpContent(llmContent);
          const wrapped = limited.content.map((block) =>
            block.type === 'text'
              ? {
                  type: 'text' as const,
                  text: `<untrusted_mcp_output server="${serverId}" tool="${remote.name}">\n${block.text}\n</untrusted_mcp_output>`,
                }
              : block,
          );
          return {
            output: wrapped,
            isError: callResult.isError === true,
            details: {serverId, remoteToolName: remote.name},
          };
        },
      });
      durableTools.push(durableTool);
      registered.push(namespacedName);
      this.harness.setToolApprovalRequired(
        namespacedName,
        server.requiresApproval,
      );
    }

    for (const oldName of this.registeredToolsByServer.get(serverId) ?? []) {
      if (!registered.includes(oldName)) {
        this.harness.setToolApprovalRequired(oldName, false);
      }
    }
    this.registeredToolsByServer.set(serverId, registered);

    this.harness.installExtension(
      defineExtension({
        name: `apelles.mcp.${serverId}`,
        tools: durableTools,
      }),
    );

    return {serverId, registered, rejectedUnlisted, rejectedDrift};
  }

  hasRegisteredTools(): boolean {
    for (const names of this.registeredToolsByServer.values()) {
      if (names.length > 0) {
        return true;
      }
    }
    return false;
  }

  private createTransport(server: McpServerRecord): McpTransport {
    if (server.transport === 'stdio') {
      const parts = server.endpoint.trim().split(/\s+/);
      const [command, ...args] = parts;
      if (!command) {
        throw new Error(`MCP Server ${server.id} stdio 命令不能为空`);
      }
      return new StdioTransport({command, args});
    }
    return new StreamableHttpTransport({url: server.endpoint});
  }

  async onModuleDestroy(): Promise<void> {
    await Promise.all(
      [...this.activeClients.values()].map((client) =>
        client.close().catch(() => {}),
      ),
    );
    this.activeClients.clear();
  }
}
