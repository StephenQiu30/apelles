import {randomUUID} from 'node:crypto';
import {Inject, Injectable, NotFoundException, Optional} from '@nestjs/common';
import {agentConfig} from '../core/config/agent.config.js';
import type {AgentConfig} from '../core/config/agent.config.js';
import type {
  MemoryKind,
  MemoryScope,
  MemoryStatus,
  Prisma,
} from '../generated/prisma/client.js';
import {PrismaService} from '../prisma/prisma.service.js';

export interface MemorySourceRef {
  readonly sourceId: string;
  readonly versionId: string;
}

export interface LongTermMemoryRecord {
  readonly id: string;
  readonly workspaceId: string;
  readonly userId: string;
  readonly scope: MemoryScope;
  readonly kind: MemoryKind;
  readonly summary: string;
  readonly tags: string[];
  readonly sourceRunId: string;
  readonly sourceRefs: MemorySourceRef[];
  readonly importance: number;
  readonly status: MemoryStatus;
  readonly expiresAt?: string;
  readonly lastRecalledAt?: string;
  readonly createdAt: string;
  readonly updatedAt: string;
}

export interface SaveMemoryInput {
  readonly workspaceId: string;
  readonly userId: string;
  readonly scope?: MemoryScope;
  readonly kind: MemoryKind;
  readonly summary: string;
  readonly tags?: readonly string[];
  readonly sourceRunId?: string;
  readonly sourceRefs?: readonly MemorySourceRef[];
  readonly importance?: number;
  readonly expiresAt?: string;
}

export interface RecallMemoryInput {
  readonly workspaceId: string;
  readonly userId: string;
  readonly query?: string;
  readonly kind?: MemoryKind;
  readonly includeWorkspace?: boolean;
  readonly revokedSourceRefs?: readonly MemorySourceRef[];
  readonly limit?: number;
}

function parseSourceRefs(raw: unknown): MemorySourceRef[] {
  if (!Array.isArray(raw)) {
    return [];
  }
  const refs: MemorySourceRef[] = [];
  for (const item of raw) {
    if (
      typeof item === 'object' &&
      item !== null &&
      'sourceId' in item &&
      typeof item.sourceId === 'string'
    ) {
      const versionId =
        'versionId' in item && typeof item.versionId === 'string'
          ? item.versionId
          : '';
      refs.push({sourceId: item.sourceId, versionId});
    }
  }
  return refs;
}

export function referencesRevokedSource(
  refs: readonly MemorySourceRef[],
  revoked: readonly MemorySourceRef[] | undefined,
): boolean {
  if (!revoked || revoked.length === 0 || refs.length === 0) {
    return false;
  }
  return refs.some((ref) =>
    revoked.some(
      (rev) =>
        rev.sourceId === ref.sourceId &&
        (rev.versionId === '' || rev.versionId === ref.versionId),
    ),
  );
}

function scoreRecord(record: LongTermMemoryRecord, query?: string): number {
  const recencyBonus = Math.max(
    0,
    10 -
      (Date.now() - Date.parse(record.updatedAt)) / (1000 * 60 * 60 * 24 * 7),
  );
  let score = record.importance * 10 + recencyBonus;
  if (query && query.trim().length > 0) {
    const terms = query
      .trim()
      .toLowerCase()
      .split(/\s+/)
      .filter((t) => t.length > 0);
    const haystack = `${record.summary} ${record.tags.join(' ')}`.toLowerCase();
    for (const term of terms) {
      if (haystack.includes(term)) {
        score += 25;
      }
    }
  }
  return score;
}

/**
 * Prisma-backed long-term semantic memory service (with pure in-memory fallback
 * exclusively when `AGENT_STORAGE_MODE=memory` in isolated unit tests).
 */
@Injectable()
export class MemoryService {
  private readonly fallbackRecords = new Map<string, LongTermMemoryRecord>();

  constructor(
    @Inject(agentConfig.KEY) private readonly config: AgentConfig,
    @Optional() private readonly prisma?: PrismaService,
  ) {}

  private usePrisma(): PrismaService | undefined {
    return this.config.storageMode === 'prisma' ? this.prisma : undefined;
  }

  async saveMemory(input: SaveMemoryInput): Promise<LongTermMemoryRecord> {
    const scope: MemoryScope = input.scope ?? 'user';
    const importance = Math.min(5, Math.max(1, input.importance ?? 3));
    const tags = [...(input.tags ?? [])];
    const sourceRefs = [...(input.sourceRefs ?? [])];
    const prisma = this.usePrisma();

    if (prisma) {
      const row = await prisma.agentMemory.create({
        data: {
          workspaceId: input.workspaceId,
          userId: input.userId,
          scope,
          kind: input.kind,
          summary: input.summary.trim(),
          tags,
          sourceRunId: input.sourceRunId ?? '',
          sourceRefs: sourceRefs as unknown as Prisma.InputJsonValue,
          importance,
          status: 'active',
          expiresAt: input.expiresAt ? new Date(input.expiresAt) : null,
        },
      });
      return this.toRecord(row);
    }

    const now = new Date().toISOString();
    const record: LongTermMemoryRecord = {
      id: randomUUID(),
      workspaceId: input.workspaceId,
      userId: input.userId,
      scope,
      kind: input.kind,
      summary: input.summary.trim(),
      tags,
      sourceRunId: input.sourceRunId ?? '',
      sourceRefs,
      importance,
      status: 'active',
      ...(input.expiresAt ? {expiresAt: input.expiresAt} : {}),
      createdAt: now,
      updatedAt: now,
    };
    this.fallbackRecords.set(record.id, record);
    return record;
  }

  async recallMemories(
    input: RecallMemoryInput,
  ): Promise<LongTermMemoryRecord[]> {
    const limit = Math.min(32, Math.max(1, input.limit ?? 8));
    const includeWorkspace = input.includeWorkspace ?? true;
    const now = new Date();
    const prisma = this.usePrisma();

    let candidates: LongTermMemoryRecord[];
    if (prisma) {
      const rows = await prisma.agentMemory.findMany({
        where: {
          workspaceId: input.workspaceId,
          status: 'active',
          ...(input.kind ? {kind: input.kind} : {}),
          OR: includeWorkspace
            ? [{scope: 'user', userId: input.userId}, {scope: 'workspace'}]
            : [{scope: 'user', userId: input.userId}],
          AND: [
            {
              OR: [{expiresAt: null}, {expiresAt: {gt: now}}],
            },
          ],
        },
        orderBy: [{importance: 'desc'}, {updatedAt: 'desc'}],
        take: Math.max(limit * 4, 32),
      });
      candidates = rows.map((row) => this.toRecord(row));
    } else {
      candidates = [...this.fallbackRecords.values()].filter((rec) => {
        if (rec.workspaceId !== input.workspaceId || rec.status !== 'active') {
          return false;
        }
        if (rec.scope === 'user' && rec.userId !== input.userId) {
          return false;
        }
        if (rec.scope === 'workspace' && !includeWorkspace) {
          return false;
        }
        if (input.kind && rec.kind !== input.kind) {
          return false;
        }
        if (rec.expiresAt && Date.parse(rec.expiresAt) <= now.getTime()) {
          return false;
        }
        return true;
      });
    }

    const filtered = candidates.filter(
      (rec) =>
        !referencesRevokedSource(rec.sourceRefs, input.revokedSourceRefs),
    );
    const ranked = filtered
      .sort((a, b) => scoreRecord(b, input.query) - scoreRecord(a, input.query))
      .slice(0, limit);

    if (prisma && ranked.length > 0) {
      await prisma.agentMemory.updateMany({
        where: {id: {in: ranked.map((r) => r.id)}},
        data: {lastRecalledAt: now},
      });
    }
    return ranked;
  }

  async forgetMemory(
    workspaceId: string,
    userId: string,
    memoryId: string,
  ): Promise<void> {
    const prisma = this.usePrisma();
    if (prisma) {
      const result = await prisma.agentMemory.updateMany({
        where: {
          id: memoryId,
          workspaceId,
          userId,
          status: {not: 'deleted'},
        },
        data: {status: 'deleted'},
      });
      if (result.count === 0) {
        throw new NotFoundException({error: '未找到可删除的长期记忆'});
      }
      return;
    }

    const existing = this.fallbackRecords.get(memoryId);
    if (
      !existing ||
      existing.workspaceId !== workspaceId ||
      existing.userId !== userId ||
      existing.status === 'deleted'
    ) {
      throw new NotFoundException({error: '未找到可删除的长期记忆'});
    }
    this.fallbackRecords.set(memoryId, {
      ...existing,
      status: 'deleted',
      updatedAt: new Date().toISOString(),
    });
  }

  async revokeBySource(
    workspaceId: string,
    ref: MemorySourceRef,
  ): Promise<number> {
    const prisma = this.usePrisma();
    if (prisma) {
      const rows = await prisma.agentMemory.findMany({
        where: {workspaceId, status: 'active'},
        select: {id: true, sourceRefs: true},
      });
      const matchingIds = rows
        .filter((row) =>
          referencesRevokedSource(parseSourceRefs(row.sourceRefs), [ref]),
        )
        .map((row) => row.id);
      if (matchingIds.length === 0) {
        return 0;
      }
      const res = await prisma.agentMemory.updateMany({
        where: {id: {in: matchingIds}},
        data: {status: 'revoked'},
      });
      return res.count;
    }

    let revokedCount = 0;
    const now = new Date().toISOString();
    for (const [id, rec] of this.fallbackRecords.entries()) {
      if (
        rec.workspaceId === workspaceId &&
        rec.status === 'active' &&
        referencesRevokedSource(rec.sourceRefs, [ref])
      ) {
        this.fallbackRecords.set(id, {
          ...rec,
          status: 'revoked',
          updatedAt: now,
        });
        revokedCount += 1;
      }
    }
    return revokedCount;
  }

  private toRecord(row: {
    id: string;
    workspaceId: string;
    userId: string;
    scope: MemoryScope;
    kind: MemoryKind;
    summary: string;
    tags: string[];
    sourceRunId: string;
    sourceRefs: unknown;
    importance: number;
    status: MemoryStatus;
    expiresAt: Date | null;
    lastRecalledAt: Date | null;
    createdAt: Date;
    updatedAt: Date;
  }): LongTermMemoryRecord {
    return {
      id: row.id,
      workspaceId: row.workspaceId,
      userId: row.userId,
      scope: row.scope,
      kind: row.kind,
      summary: row.summary,
      tags: [...row.tags],
      sourceRunId: row.sourceRunId,
      sourceRefs: parseSourceRefs(row.sourceRefs),
      importance: row.importance,
      status: row.status,
      ...(row.expiresAt ? {expiresAt: row.expiresAt.toISOString()} : {}),
      ...(row.lastRecalledAt
        ? {lastRecalledAt: row.lastRecalledAt.toISOString()}
        : {}),
      createdAt: row.createdAt.toISOString(),
      updatedAt: row.updatedAt.toISOString(),
    };
  }
}
