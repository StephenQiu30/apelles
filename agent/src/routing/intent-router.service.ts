import {Injectable} from '@nestjs/common';
import type {ThinkingLevel} from '@earendil-works/pi-ai';

export type IntentMode =
  'direct_chat' | 'grounded_qa' | 'tool_action' | 'deep_research' | 'clarify';

export type TaskComplexity = 'simple' | 'standard' | 'complex';

export interface RouteSkillSummary {
  readonly id: string;
  readonly name: string;
  readonly tags: readonly string[];
}

export interface RouteInput {
  readonly prompt: string;
  readonly forcedMode?: IntentMode;
  readonly explicitSkillIds?: readonly string[];
  readonly availableSkills?: readonly RouteSkillSummary[];
  readonly hasKnowledgeTools?: boolean;
  readonly hasExternalTools?: boolean;
}

export interface RouteDecision {
  readonly mode: IntentMode;
  readonly complexity: TaskComplexity;
  readonly thinkingLevel: ThinkingLevel;
  readonly recommendedSkills: string[];
  readonly estimatedRisk: 'read_only' | 'has_side_effect';
  readonly tier: 'L0' | 'L1';
  readonly reason: string;
}

const greetingPattern =
  /^(?:你好|您好|hi|hello|hey|早上好|晚上好|谢谢|感谢|测试|ping)[!！?？。.\s]*$/i;
const writeRiskPattern =
  /(?:删除|移除|清空|覆盖|发布|撤回|修改|更新|写入|提交|delete|remove|drop|publish|revoke|update|write)/i;
const researchPattern =
  /(?:对比|比较|核查|复核|全面分析|逐条|冲突|矛盾|多份|历史版本|审查|评审|compare|audit|verify|conflict)/i;
const qaPattern =
  /(?:出处|原文|设定|剧本|分镜|文档|资料|知识库|哪里写|第几|是谁|什么道具|source|citation|quote|doc)/i;

function thinkingLevelForComplexity(complexity: TaskComplexity): ThinkingLevel {
  switch (complexity) {
    case 'simple':
      return 'minimal';
    case 'standard':
      return 'low';
    case 'complex':
      return 'medium';
  }
}

function matchCandidateSkills(
  prompt: string,
  skills: readonly RouteSkillSummary[],
): string[] {
  if (skills.length === 0) {
    return [];
  }
  const lower = prompt.toLowerCase();
  const matched: string[] = [];
  for (const skill of skills) {
    const keywords = [
      skill.id.toLowerCase(),
      skill.name.toLowerCase(),
      ...skill.tags.map((t) => t.toLowerCase()),
    ];
    if (keywords.some((kw) => kw.length >= 2 && lower.includes(kw))) {
      matched.push(skill.id);
    }
  }
  return matched.slice(0, 3);
}

/**
 * Tiered AI-native intent router feeding Pi Durable's native `thinkingLevel`
 * and skill recommendations before each submission.
 */
@Injectable()
export class IntentRouterService {
  route(input: RouteInput): RouteDecision {
    const prompt = input.prompt.trim();
    const skills = input.availableSkills ?? [];
    const allowedSkillIds = new Set(skills.map((s) => s.id));
    const risk: 'read_only' | 'has_side_effect' = writeRiskPattern.test(prompt)
      ? 'has_side_effect'
      : 'read_only';

    if (input.forcedMode) {
      const complexity: TaskComplexity =
        input.forcedMode === 'deep_research'
          ? 'complex'
          : input.forcedMode === 'direct_chat'
            ? 'simple'
            : 'standard';
      const explicit = (input.explicitSkillIds ?? []).filter((id) =>
        allowedSkillIds.has(id),
      );
      return {
        mode: input.forcedMode,
        complexity,
        thinkingLevel: thinkingLevelForComplexity(complexity),
        recommendedSkills:
          explicit.length > 0 ? explicit : matchCandidateSkills(prompt, skills),
        estimatedRisk: risk,
        tier: 'L0',
        reason: 'explicit_mode',
      };
    }

    const slashMatch = /^\/([a-z0-9][a-z0-9_-]{0,63})\b/i.exec(prompt);
    if (slashMatch?.[1] && allowedSkillIds.has(slashMatch[1])) {
      return {
        mode: 'tool_action',
        complexity: 'standard',
        thinkingLevel: 'low',
        recommendedSkills: [slashMatch[1]],
        estimatedRisk: risk,
        tier: 'L0',
        reason: 'explicit_slash_skill',
      };
    }

    if (greetingPattern.test(prompt)) {
      return {
        mode: 'direct_chat',
        complexity: 'simple',
        thinkingLevel: 'minimal',
        recommendedSkills: [],
        estimatedRisk: 'read_only',
        tier: 'L0',
        reason: 'trivial_greeting',
      };
    }

    const recommendedSkills = matchCandidateSkills(prompt, skills);
    if (researchPattern.test(prompt) || prompt.length > 300) {
      return {
        mode: 'deep_research',
        complexity: 'complex',
        thinkingLevel: 'medium',
        recommendedSkills,
        estimatedRisk: risk,
        tier: 'L1',
        reason: 'complex_research_heuristic',
      };
    }
    if (input.hasKnowledgeTools && qaPattern.test(prompt)) {
      return {
        mode: 'grounded_qa',
        complexity: 'standard',
        thinkingLevel: 'low',
        recommendedSkills,
        estimatedRisk: risk,
        tier: 'L1',
        reason: 'grounded_qa_heuristic',
      };
    }
    if (
      risk === 'has_side_effect' ||
      recommendedSkills.length > 0 ||
      input.hasExternalTools
    ) {
      return {
        mode: 'tool_action',
        complexity: 'standard',
        thinkingLevel: 'low',
        recommendedSkills,
        estimatedRisk: risk,
        tier: 'L1',
        reason: 'tool_action_heuristic',
      };
    }
    return {
      mode: 'direct_chat',
      complexity: 'simple',
      thinkingLevel: 'minimal',
      recommendedSkills,
      estimatedRisk: 'read_only',
      tier: 'L1',
      reason: 'default_direct_chat',
    };
  }
}
