import {createHash} from 'node:crypto';
import {readdir, readFile, stat} from 'node:fs/promises';
import {join, relative, resolve, sep} from 'node:path';
import {requiredRuntimeTag} from './types.ts';
import type {SkillAttachment, SkillPackage} from './types.ts';

const validSkillIdPattern = /^[a-z0-9][a-z0-9_-]{0,63}$/;
const maxSkillBodyBytes = 64 * 1024;
const maxAttachmentBytes = 128 * 1024;
const maxAttachmentsPerSkill = 16;

export interface ParsedSkillDocument {
  name: string;
  description: string;
  runtimeTag?: string;
  tags: string[];
  recommendedTools: string[];
  body: string;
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
  if (
    segments.some(
      (seg) => seg === '' || seg === '.' || seg === '..' || seg.includes('\0'),
    )
  ) {
    return false;
  }
  return true;
}

/**
 * Parses a SKILL.md document with simple YAML frontmatter.
 * Only skills declaring `metadata.runtime: apelles-agent` are eligible for runtime sync.
 */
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
      for (const item of parseInlineList(rawVal)) {
        tags.push(item);
      }
    } else if (!indented && key === 'recommended_tools') {
      for (const item of parseInlineList(rawVal)) {
        recommendedTools.push(item);
      }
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

/**
 * Loads only audited, explicitly opted-in runtime skills (`metadata.runtime: apelles-agent`)
 * from a skills root directory (e.g. `.agents/skills/`). Developer skills without the tag or
 * outside `enabledSkillIds` are strictly ignored.
 */
export async function loadRuntimeSkillsFromDirectory(
  rootDir: string,
  enabledSkillIds?: ReadonlySet<string>,
): Promise<SkillPackage[]> {
  let entries;
  try {
    entries = await readdir(rootDir, {withFileTypes: true});
  } catch {
    return [];
  }

  const packages: SkillPackage[] = [];
  for (const entry of entries) {
    if (!entry.isDirectory()) {
      continue;
    }
    const skillId = entry.name;
    if (!validSkillIdPattern.test(skillId)) {
      continue;
    }
    if (enabledSkillIds && !enabledSkillIds.has(skillId)) {
      continue;
    }
    const skillDir = resolve(rootDir, skillId);
    const skillFile = join(skillDir, 'SKILL.md');
    let raw: string;
    try {
      raw = await readFile(skillFile, 'utf8');
    } catch {
      continue;
    }
    let parsed: ParsedSkillDocument;
    try {
      parsed = parseSkillMarkdown(raw);
    } catch {
      continue;
    }
    if (parsed.runtimeTag !== requiredRuntimeTag) {
      continue;
    }

    const attachments: Record<string, SkillAttachment> = {};
    await collectAttachments(skillDir, skillDir, attachments);

    const attachmentPaths = Object.keys(attachments).sort();
    const digestSource = JSON.stringify({
      id: skillId,
      name: parsed.name,
      description: parsed.description,
      body: parsed.body,
      attachments: attachmentPaths.map((p) => [p, attachments[p]?.contentHash]),
    });
    const contentHash = sha256Hex(digestSource);

    packages.push({
      id: skillId,
      name: parsed.name,
      description: parsed.description,
      runtimeTag: parsed.runtimeTag,
      versionId: `${skillId}@${contentHash.slice(0, 12)}`,
      contentHash,
      tags: parsed.tags,
      recommendedTools: parsed.recommendedTools,
      attachmentPaths,
      body: parsed.body,
      attachments,
    });
  }
  return packages;
}

async function collectAttachments(
  rootDir: string,
  currentDir: string,
  out: Record<string, SkillAttachment>,
): Promise<void> {
  const entries = await readdir(currentDir, {withFileTypes: true});
  for (const entry of entries) {
    if (Object.keys(out).length >= maxAttachmentsPerSkill) {
      return;
    }
    if (entry.isSymbolicLink()) {
      continue; // Never follow symlinks inside untrusted skill directories.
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
