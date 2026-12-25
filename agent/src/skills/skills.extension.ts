import {
  defineDoc,
  defineExtension,
  defineTool,
  section,
} from '@earendil-works/pi-durable';
import {obj, str} from '@earendil-works/pi-schema';
import type {SkillsService} from './skills.service.js';

// eslint-disable-next-line @typescript-eslint/consistent-type-definitions
export type PinnedSkillEntry = {
  versionId: string;
  contentHash: string;
};

// eslint-disable-next-line @typescript-eslint/consistent-type-definitions
export type PinnedSkillsDocState = {
  allowedSkillIds: string[];
  recommendedSkills: string[];
  pins: Record<string, PinnedSkillEntry>;
};

/** Conversation-scoped durable document pinning loaded skill versions across restarts. */
export const PinnedSkillsDoc = defineDoc<PinnedSkillsDocState>({
  kind: 'apelles.pinned_skills',
  version: 1,
  scope: 'conversation',
  history: 'latest',
  fork: 'current',
  initial: () => ({
    allowedSkillIds: [],
    recommendedSkills: [],
    pins: {},
  }),
  checkpointWhen: () => false,
});

const loadSkillParams = obj({
  skillId: str({minLength: 1, maxLength: 64, description: '目标 Skill ID'}),
});

const readSkillFileParams = obj({
  skillId: str({minLength: 1, maxLength: 64, description: '目标 Skill ID'}),
  relativePath: str({
    minLength: 1,
    maxLength: 256,
    description: 'Skill 包内相对附件路径',
  }),
});

/** Pi Durable native progressive-disclosure Skills extension. */
export function createSkillsExtension(skillsService: SkillsService) {
  const loadSkillTool = defineTool({
    name: 'load_skill',
    description:
      '按需加载当前会话获准使用的 Skill 正文指令，并锁定版本哈希以确保同会话一致性。',
    parameters: loadSkillParams,
    replay: 'safe',
    execute: async (args, api, context) => {
      const doc = await api.snapshot(
        PinnedSkillsDoc,
        api.conversationId,
        context,
      );
      if (
        doc &&
        doc.allowedSkillIds.length > 0 &&
        !doc.allowedSkillIds.includes(args.skillId)
      ) {
        throw new Error(`当前会话无权加载 Skill: ${args.skillId}`);
      }
      const existingPin = doc?.pins[args.skillId];
      const loaded = await skillsService.loadSkill(
        args.skillId,
        existingPin?.versionId,
        api.conversationId,
      );
      if (!loaded) {
        throw new Error(`未找到已启用的 Skill: ${args.skillId}`);
      }
      await api.commit(async (tx) => {
        const pinned = await tx.doc(PinnedSkillsDoc, api.conversationId);
        pinned.pins[args.skillId] = {
          versionId: loaded.versionId,
          contentHash: loaded.contentHash,
        };
      }, context);

      const attachmentNote =
        loaded.attachmentPaths.length > 0
          ? `\n可用附件（按需调用 read_skill_file）：${loaded.attachmentPaths.join(', ')}`
          : '';
      return {
        output: [
          {
            type: 'text',
            text: `<skill_instructions id="${loaded.id}" version="${loaded.versionId}" sha256="${loaded.contentHash}">\n${loaded.body}${attachmentNote}\n</skill_instructions>`,
          },
        ],
        details: {
          skillId: loaded.id,
          versionId: loaded.versionId,
          contentHash: loaded.contentHash,
        },
      };
    },
  });

  const readSkillFileTool = defineTool({
    name: 'read_skill_file',
    description: '读取已加载 Skill 固定版本中的附属参考文档（禁止路径穿越）。',
    parameters: readSkillFileParams,
    replay: 'safe',
    execute: async (args, api, context) => {
      const doc = await api.snapshot(
        PinnedSkillsDoc,
        api.conversationId,
        context,
      );
      const pin = doc?.pins[args.skillId];
      if (!pin) {
        throw new Error(`请先调用 load_skill("${args.skillId}") 再读取附件`);
      }
      const file = await skillsService.readSkillFile(
        args.skillId,
        args.relativePath,
        pin.versionId,
      );
      if (!file) {
        throw new Error(
          `Skill ${args.skillId} 不存在附件 ${args.relativePath}`,
        );
      }
      return {
        output: [
          {
            type: 'text',
            text: `<skill_attachment id="${args.skillId}" path="${args.relativePath}" sha256="${file.contentHash}">\n${file.content}\n</skill_attachment>`,
          },
        ],
        details: {
          skillId: args.skillId,
          relativePath: args.relativePath,
          contentHash: file.contentHash,
        },
      };
    },
  });

  return defineExtension({
    name: 'apelles.skills',
    sections: [
      section('available_skills_catalog', async (input, context) => {
        const doc = await input.read.snapshot(
          PinnedSkillsDoc,
          input.conversationId,
          context,
        );
        const allowedIds =
          doc && doc.allowedSkillIds.length > 0
            ? doc.allowedSkillIds
            : undefined;
        const catalog = await skillsService.listCatalog(allowedIds);
        if (catalog.length === 0) {
          return undefined;
        }
        const recommended = new Set(doc?.recommendedSkills ?? []);
        const pinnedIds = Object.keys(doc?.pins ?? {});
        const lines = catalog.map((skill) => {
          const hint = recommended.has(skill.id) ? ' [推荐]' : '';
          return `- ${skill.id} (${skill.versionId})${hint}: ${skill.description}`;
        });
        const activeNote =
          pinnedIds.length > 0
            ? `\n已激活锁定技能：${pinnedIds.join(', ')}`
            : '';
        return `以下是当前角色获准使用的 Skill 摘要目录。需要某个技能的详细规范时请调用 load_skill(skillId) 按需加载：\n${lines.join('\n')}${activeNote}`;
      }),
    ],
    tools: [loadSkillTool, readSkillFileTool],
  });
}
