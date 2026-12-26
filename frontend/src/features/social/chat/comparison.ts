import type {Material} from '../context';

export type Decision = [string, string] | 'dismissed';
export interface Choice {
  body: string;
  result?: Decision;
}

export function comparisonPrompt(
  agent: string,
  message: string,
  id: string,
): Choice | undefined {
  if (
    !['apelles', 'atlas'].includes(agent) ||
    !/(比较|对比|对照|差异|区别|\bcompare\b)/i.test(message)
  )
    return;
  // Only the application issues a control. Never parse the user's message as MDX.
  return {body: '选择两份资料，对照原文。\n\n<Choice ref="' + id + '" />'};
}

export const examples: Material[] = [
  {
    id: 'sample-sunrise',
    title: '清晨路线',
    author: '示例资料',
    text: '在海边集合。\n沿栈道向东走，拍日出。\n预计用时 40 分钟。',
  },
  {
    id: 'sample-sunset',
    title: '日落路线',
    author: '示例资料',
    text: '在海边集合。\n沿堤岸向西走，在灯塔看日落。\n预计用时 60 分钟。',
  },
];

export function compareLines(left: string, right: string) {
  const parts = (text: string) =>
    text
      .split(/\r?\n/)
      .map((s) => s.trim())
      .filter(Boolean);
  const a = parts(left);
  const b = parts(right);
  const aSet = new Set(a);
  const bSet = new Set(b);
  return {
    shared: [...aSet].filter((s) => bSet.has(s)),
    onlyLeft: [...aSet].filter((s) => !bSet.has(s)),
    onlyRight: [...bSet].filter((s) => !aSet.has(s)),
  };
}
