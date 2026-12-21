export const requiredRuntimeTag = 'apelles-agent';

export interface SkillMetadata {
  id: string;
  name: string;
  description: string;
  versionId: string;
  contentHash: string;
  tags: string[];
  recommendedTools: string[];
  attachmentPaths: string[];
}

export interface SkillAttachment {
  relativePath: string;
  contentHash: string;
  content: string;
}

export interface SkillPackage extends SkillMetadata {
  runtimeTag: string;
  body: string;
  attachments: Record<string, SkillAttachment>;
}

export interface SkillPin {
  skillId: string;
  versionId: string;
  contentHash: string;
}

export interface SkillRegistryPort {
  listCatalog(allowedIds?: readonly string[]): SkillMetadata[];
  loadSkill(skillId: string, pinned?: SkillPin): SkillPackage;
  readAttachment(
    skillId: string,
    relativePath: string,
    pinned: SkillPin,
  ): SkillAttachment;
}
