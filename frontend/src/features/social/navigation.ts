export const sections = {
  home: '首页',
  explore: '探索',
  agents: '智能体',
  messages: '消息',
  activity: '通知',
  knowledge: '知识库',
  profile: '个人主页',
} as const;
export type SocialView = keyof typeof sections;

export const views = Object.keys(sections) as SocialView[];

export function socialView(value: string | null | undefined): SocialView {
  return views.find((key) => key === value) ?? 'home';
}

export function destination(view: SocialView) {
  return view === 'home' ? '/' : '/?view=' + view;
}

export function socialTitle(view: SocialView) {
  return (view === 'home' ? '社区' : sections[view]) + ' · Apelles';
}
