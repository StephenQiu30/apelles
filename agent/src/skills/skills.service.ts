import {createHash} from 'node:crypto';
import {readdir, readFile, stat} from 'node:fs/promises';
import {join, relative, resolve, sep} from 'node:path';
import {Inject, Injectable, Logger, Optional} from '@nestjs/common';
import type {OnModuleInit} from '@nestjs/common';
import {agentConfig} from '../core/config/agent.config.js';
import type {AgentConfig} from '../core/config/agent.config.js';
import {PrismaService} from '../prisma/prisma.service.js';

export const requiredRuntimeTag = 'apelles-agent';

const validSkillIdPattern = /^[a-z0-9][a-z0-9_-]{0,63}$/;
const maxSkillBodyBytes = 64 * 1024;
const maxAttachmentBytes = 128 * 1024;
const maxAttachmentsPerSkill = 16;

export interface SkillMetadata {
  readonly id: string;
  readonly name: string;
  readonly description: string;
  readonly versionId: string;
  readonly contentHash: string;
  readonly tags: string[];
  readonly recommendedTools: string[];
  readonly attachmentPaths: string[];
}

export interface LoadedSkill extends SkillMetadata {
  readonly body: string;
}

export interface SkillSyncReport {
  readonly synced: string[];
  readonly unchanged: string[];
  readonly skipped: string[];
}

interface ParsedSkillDocument {
  readonly name: string;
  readonly description: string;
  readonly runtimeTag?: string;
  readonly tags: string[];
  readonly recommendedTools: string[];
  readonly body: string;
}

interface SkillAttachmentRecord {
  readonly relativePath: string;
  readonly contentHash: string;
  readonly content: string;
}

interface InMemorySkillPackage extends LoadedSkill {
  readonly attachments: Record<string, SkillAttachmentRecord>;
}

export function sha256Hex(content: string): string {
  return createHash('sha256').update(content, 'utf8').digest('hex');
}

export function isSafeRelativeSkillPath(relativePath: string): boolean {
  if (
    !relativePath ||
    relativePath.startsWith('/') ||
    relativePath.includes('\\')
  ) {
    return false;
  }
  const segments = relativePath.split('/');
  return !segments.some(
    (seg) => seg === '' || seg === '.' || seg === '..' || seg.includes('\0'),
  );
}

function parseInlineList(value: string): string[] {
  const inner = value.replace(/^\[|\]$/g, '').trim();
  if (!inner) {
    return [];
  }
  return inner
    .split(',')
    .map((item) => item.trim().replace(/^["']|["']$/g, ''))
    .filter((item) => item.length > 0);
}

export function parseSkillMarkdown(raw: string): ParsedSkillDocument {
  const normalized = raw.replace(/\r\n/g, '\n');
  if (!normalized.startsWith('---\n')) {
    throw new Error('SKILL.md 缺少 frontmatter');
  }
  const endIdx = normalized.indexOf('\n---\n', 4);
  if (endIdx < 0) {
    throw new Error('SKILL.md frontmatter 未闭合');
  }
  const frontmatter = normalized.slice(4, endIdx);
  const body = normalized.slice(endIdx + 5).trim();
  if (Buffer.byteLength(body, 'utf8') > maxSkillBodyBytes) {
    throw new Error('SKILL.md 正文超过大小限制');
  }

  let name = '';
  let description = '';
  let runtimeTag: string | undefined;
  const tags: string[] = [];
  const recommendedTools: string[] = [];
  let inMetadata = false;

  for (const line of frontmatter.split('\n')) {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith('#')) {
      continue;
    }
    const indented = line.startsWith('  ') || line.startsWith('\t');
    if (!indented) {
      inMetadata = false;
    }
    const colon = trimmed.indexOf(':');
    if (colon < 0) {
      continue;
    }
    const key = trimmed.slice(0, colon).trim();
    const rawVal = trimmed
      .slice(colon + 1)
      .trim()
      .replace(/^["']|["']$/g, '');

    if (!indented && key === 'metadata') {
      inMetadata = true;
      continue;
    }
    if (inMetadata && key === 'runtime') {
      runtimeTag = rawVal;
      continue;
    }
    if (!indented && key === 'name') {
      name = rawVal;
    } else if (!indented && key === 'description') {
      description = rawVal;
    } else if (!indented && key === 'tags') {
      tags.push(...parseInlineList(rawVal));
    } else if (!indented && key === 'recommended_tools') {
      recommendedTools.push(...parseInlineList(rawVal));
    }
  }

  if (!name || !description) {
    throw new Error('SKILL.md 缺少必填字段 name 或 description');
  }

  return {
    name,
    description,
    ...(runtimeTag ? {runtimeTag} : {}),
    tags,
    recommendedTools,
    body,
  };
}

async function collectAttachments(
  rootDir: string,
  currentDir: string,
  out: Record<string, SkillAttachmentRecord>,
): Promise<void> {
  const entries = await readdir(currentDir, {withFileTypes: true});
  for (const entry of entries) {
    if (Object.keys(out).length >= maxAttachmentsPerSkill) {
      return;
    }
    if (entry.isSymbolicLink()) {
      continue;
    }
    const fullPath = resolve(currentDir, entry.name);
    if (!fullPath.startsWith(rootDir + sep)) {
      continue;
    }
    if (entry.isDirectory()) {
      await collectAttachments(rootDir, fullPath, out);
      continue;
    }
    if (!entry.isFile() || entry.name === 'SKILL.md') {
      continue;
    }
    const rel = relative(rootDir, fullPath).split(sep).join('/');
    if (!isSafeRelativeSkillPath(rel)) {
      continue;
    }
    const info = await stat(fullPath);
    if (info.size > maxAttachmentBytes) {
      continue;
    }
    const content = await readFile(fullPath, 'utf8');
    out[rel] = {
      relativePath: rel,
      contentHash: sha256Hex(content),
      content,
    };
  }
}

/**
 * Syncs audited `.agents/skills/` packages (`metadata.runtime: apelles-agent`)
 * into Prisma immutable version tables and serves version-pinned progressive disclosure.
 */
@Injectable()
export class SkillsService implements OnModuleInit {
  private readonly logger = new Logger(SkillsService.name);
  private readonly fallbackPackages = new Map<string, InMemorySkillPackage>();

  constructor(
    @Inject(agentConfig.KEY) private readonly config: AgentConfig,
    @Optional() private readonly prisma?: PrismaService,
  ) {}

  private usePrisma(): PrismaService | undefined {
    return this.config.storageMode === 'prisma' ? this.prisma : undefined;
  }

  async onModuleInit(): Promise<void> {
    if (this.config.skills) {
      const report = await this.syncFromDirectory(
        this.config.skills.dir,
        this.config.skills.enabledIds,
      );
      if (report.synced.length > 0 || report.unchanged.length > 0) {
        this.logger.log(
          `Synced runtime skills: ${report.synced.length} updated, ${report.unchanged.length} unchanged`,
        );
      }
    }
  }

  async syncFromDirectory(
    rootDir: string,
    enabledSkillIds?: readonly string[],
  ): Promise<SkillSyncReport> {
    const enabledSet = enabledSkillIds ? new Set(enabledSkillIds) : undefined;
    const report: {synced: string[]; unchanged: string[]; skipped: string[]} = {
      synced: [],
      unchanged: [],
      skipped: [],
    };

    let entries;
    try {
      entries = await readdir(rootDir, {withFileTypes: true});
    } catch {
      return report;
    }

    const prisma = this.usePrisma();
    for (const entry of entries) {
      if (!entry.isDirectory()) {
        continue;
      }
      const skillId = entry.name;
      if (
        !validSkillIdPattern.test(skillId) ||
        (enabledSet && !enabledSet.has(skillId))
      ) {
        report.skipped.push(skillId);
        continue;
      }
      const skillDir = resolve(rootDir, skillId);
      let raw: string;
      try {
        raw = await readFile(join(skillDir, 'SKILL.md'), 'utf8');
      } catch {
        report.skipped.push(skillId);
        continue;
      }
      let parsed: ParsedSkillDocument;
      try {
        parsed = parseSkillMarkdown(raw);
      } catch {
        report.skipped.push(skillId);
        continue;
      }
      if (parsed.runtimeTag !== requiredRuntimeTag) {
        report.skipped.push(skillId);
        continue;
      }

      const attachments: Record<string, SkillAttachmentRecord> = {};
      await collectAttachments(skillDir, skillDir, attachments);
      const attachmentPaths = Object.keys(attachments).sort();
      const contentHash = sha256Hex(
        JSON.stringify({
          id: skillId,
          name: parsed.name,
          description: parsed.description,
          body: parsed.body,
          attachments: attachmentPaths.map((p) => [
            p,
            attachments[p]?.contentHash,
          ]),
        }),
      );

      if (prisma) {
        const status = await prisma.$transaction(async (tx) => {
          await tx.agentSkill.upsert({
            where: {id: skillId},
            create: {
              id: skillId,
              name: parsed.name,
              description: parsed.description,
              enabled: true,
            },
            update: {
              name: parsed.name,
              description: parsed.description,
              enabled: true,
            },
          });
          const existingVersion = await tx.agentSkillVersion.findUnique({
            where: {skillId_contentHash: {skillId, contentHash}},
            select: {id: true},
          });
          if (existingVersion) {
            await tx.agentSkill.update({
              where: {id: skillId},
              data: {currentVersionId: existingVersion.id},
            });
            return 'unchanged' as const;
          }
          const created = await tx.agentSkillVersion.create({
            data: {
              skillId,
              contentHash,
              runtimeTag: requiredRuntimeTag,
              body: parsed.body,
              tags: parsed.tags,
              recommendedTools: parsed.recommendedTools,
              files: {
                create: attachmentPaths.map((relPath) => {
                  const file = attachments[relPath];
                  if (!file) {
                    throw new Error(`Missing attachment ${relPath}`);
                  }
                  return {
                    relativePath: file.relativePath,
                    contentHash: file.contentHash,
                    content: file.content,
                  };
                }),
              },
            },
          });
          await tx.agentSkill.update({
            where: {id: skillId},
            data: {currentVersionId: created.id},
          });
          return 'synced' as const;
        });
        if (status === 'synced') {
          report.synced.push(skillId);
        } else {
          report.unchanged.push(skillId);
        }
      } else {
        const existing = this.fallbackPackages.get(skillId);
        if (existing?.contentHash === contentHash) {
          report.unchanged.push(skillId);
        } else {
          this.fallbackPackages.set(skillId, {
            id: skillId,
            name: parsed.name,
            description: parsed.description,
            versionId: `${skillId}@${contentHash.slice(0, 12)}`,
            contentHash,
            tags: parsed.tags,
            recommendedTools: parsed.recommendedTools,
            attachmentPaths,
            body: parsed.body,
            attachments,
          });
          report.synced.push(skillId);
        }
      }
    }
    return report;
  }

  async listCatalog(allowedIds?: readonly string[]): Promise<SkillMetadata[]> {
    const allowed = allowedIds ? new Set(allowedIds) : undefined;
    const prisma = this.usePrisma();
    if (prisma) {
      const skills = await prisma.agentSkill.findMany({
        where: {
          enabled: true,
          currentVersionId: {not: null},
          ...(allowed ? {id: {in: [...allowed]}} : {}),
        },
        orderBy: {id: 'asc'},
      });
      const versionIds = skills
        .map((s) => s.currentVersionId)
        .filter((v): v is string => v !== null);
      if (versionIds.length === 0) {
        return [];
      }
      const versions = await prisma.agentSkillVersion.findMany({
        where: {id: {in: versionIds}},
        include: {files: {select: {relativePath: true}}},
      });
      const byId = new Map(versions.map((v) => [v.id, v]));
      const result: SkillMetadata[] = [];
      for (const skill of skills) {
        const ver = skill.currentVersionId
          ? byId.get(skill.currentVersionId)
          : undefined;
        if (!ver) {
          continue;
        }
        result.push({
          id: skill.id,
          name: skill.name,
          description: skill.description,
          versionId: ver.id,
          contentHash: ver.contentHash,
          tags: [...ver.tags],
          recommendedTools: [...ver.recommendedTools],
          attachmentPaths: ver.files.map((f) => f.relativePath).sort(),
        });
      }
      return result;
    }

    return [...this.fallbackPackages.values()]
      .filter((pkg) => !allowed || allowed.has(pkg.id))
      .sort((a, b) => a.id.localeCompare(b.id))
      .map((pkg) => ({
        id: pkg.id,
        name: pkg.name,
        description: pkg.description,
        versionId: pkg.versionId,
        contentHash: pkg.contentHash,
        tags: [...pkg.tags],
        recommendedTools: [...pkg.recommendedTools],
        attachmentPaths: [...pkg.attachmentPaths],
      }));
  }

  async loadSkill(
    skillId: string,
    pinnedVersionId?: string,
    conversationId?: number,
  ): Promise<LoadedSkill | undefined> {
    const prisma = this.usePrisma();
    if (prisma) {
      const skill = await prisma.agentSkill.findFirst({
        where: {id: skillId, enabled: true},
      });
      if (!skill) {
        return undefined;
      }
      const targetVersionId = pinnedVersionId ?? skill.currentVersionId;
      if (!targetVersionId) {
        return undefined;
      }
      const ver = await prisma.agentSkillVersion.findFirst({
        where: {id: targetVersionId, skillId},
        include: {files: {select: {relativePath: true}}},
      });
      if (!ver) {
        return undefined;
      }
      if (conversationId !== undefined) {
        await prisma.agentRunSkillPin.upsert({
          where: {
            conversationId_skillId: {
              conversationId: BigInt(conversationId),
              skillId,
            },
          },
          create: {
            conversationId: BigInt(conversationId),
            skillId,
            versionId: ver.id,
            contentHash: ver.contentHash,
          },
          update: {},
        });
      }
      return {
        id: skill.id,
        name: skill.name,
        description: skill.description,
        versionId: ver.id,
        contentHash: ver.contentHash,
        tags: [...ver.tags],
        recommendedTools: [...ver.recommendedTools],
        attachmentPaths: ver.files.map((f) => f.relativePath).sort(),
        body: ver.body,
      };
    }

    const pkg = this.fallbackPackages.get(skillId);
    if (!pkg) {
      return undefined;
    }
    if (pinnedVersionId && pkg.versionId !== pinnedVersionId) {
      return undefined;
    }
    return {
      id: pkg.id,
      name: pkg.name,
      description: pkg.description,
      versionId: pkg.versionId,
      contentHash: pkg.contentHash,
      tags: [...pkg.tags],
      recommendedTools: [...pkg.recommendedTools],
      attachmentPaths: [...pkg.attachmentPaths],
      body: pkg.body,
    };
  }

  async readSkillFile(
    skillId: string,
    relativePath: string,
    pinnedVersionId?: string,
  ): Promise<{content: string; contentHash: string} | undefined> {
    if (!isSafeRelativeSkillPath(relativePath)) {
      throw new Error('非法的 Skill 附件路径');
    }
    const prisma = this.usePrisma();
    if (prisma) {
      let versionId = pinnedVersionId;
      if (!versionId) {
        const skill = await prisma.agentSkill.findFirst({
          where: {id: skillId, enabled: true},
          select: {currentVersionId: true},
        });
        versionId = skill?.currentVersionId ?? undefined;
      }
      if (!versionId) {
        return undefined;
      }
      const file = await prisma.agentSkillFile.findUnique({
        where: {versionId_relativePath: {versionId, relativePath}},
      });
      if (!file) {
        return undefined;
      }
      return {content: file.content, contentHash: file.contentHash};
    }

    const pkg = this.fallbackPackages.get(skillId);
    const file = pkg?.attachments[relativePath];
    if (!file) {
      return undefined;
    }
    return {content: file.content, contentHash: file.contentHash};
  }
}
