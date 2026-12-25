import {Injectable, NotFoundException} from '@nestjs/common';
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

/** Pure Prisma + PostgreSQL long-term semantic memory service. */
@Injectable()
export class MemoryService {
  constructor(private readonly prisma: PrismaService) {}

  async saveMemory(input: SaveMemoryInput): Promise<LongTermMemoryRecord> {
    const scope: MemoryScope = input.scope ?? 'user';
    const importance = Math.min(5, Math.max(1, input.importance ?? 3));
    const row = await this.prisma.agentMemory.create({
      data: {
        workspaceId: input.workspaceId,
        userId: input.userId,
        scope,
        kind: input.kind,
        summary: input.summary.trim(),
        tags: [...(input.tags ?? [])],
        sourceRunId: input.sourceRunId ?? '',
        sourceRefs: [
          ...(input.sourceRefs ?? []),
        ] as unknown as Prisma.InputJsonValue,
        importance,
        status: 'active',
        expiresAt: input.expiresAt ? new Date(input.expiresAt) : null,
      },
    });
    return this.toRecord(row);
  }

  async recallMemories(
    input: RecallMemoryInput,
  ): Promise<LongTermMemoryRecord[]> {
    const limit = Math.min(32, Math.max(1, input.limit ?? 8));
    const includeWorkspace = input.includeWorkspace ?? true;
    const now = new Date();

    const rows = await this.prisma.agentMemory.findMany({
      where: {
        workspaceId: input.workspaceId,
        status: 'active',
        ...(input.kind ? {kind: input.kind} : {}),
        OR: includeWorkspace
          ? [{scope: 'user', userId: input.userId}, {scope: 'workspace'}]
          : [{scope: 'user', userId: input.userId}],
        AND: [{OR: [{expiresAt: null}, {expiresAt: {gt: now}}]}],
      },
      orderBy: [{importance: 'desc'}, {updatedAt: 'desc'}],
      take: Math.max(limit * 4, 32),
    });

    const ranked = rows
      .map((row) => this.toRecord(row))
      .filter(
        (rec) =>
          !referencesRevokedSource(rec.sourceRefs, input.revokedSourceRefs),
      )
      .sort((a, b) => scoreRecord(b, input.query) - scoreRecord(a, input.query))
      .slice(0, limit);

    if (ranked.length > 0) {
      await this.prisma.agentMemory.updateMany({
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
    const result = await this.prisma.agentMemory.updateMany({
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
  }

  async revokeBySource(
    workspaceId: string,
    ref: MemorySourceRef,
  ): Promise<number> {
    const rows = await this.prisma.agentMemory.findMany({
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
    const res = await this.prisma.agentMemory.updateMany({
      where: {id: {in: matchingIds}},
      data: {status: 'revoked'},
    });
    return res.count;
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
