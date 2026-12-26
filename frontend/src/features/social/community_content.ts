import type {Person, Post} from './feed/model';

export function isCommunityId(id: string) {
  return typeof id === 'string' && /^[A-Za-z0-9_-]{1,160}$/.test(id);
}

export function richTextBody(value: string) {
  return value
    .trim()
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replace(/\r?\n/g, '<br>');
}

// Protected content must never provide a list title or a guest preview.
export function publicPost(
  draft: Pick<Post, 'text' | 'id' | 'publicSummary'>,
): Api.CreatePostRequest {
  const publicSummary = draft.publicSummary?.trim();
  if (!publicSummary) throw Error('缺少公开摘要');
  if (!draft.text.trim()) throw Error('缺少正文');
  return {
    body: '<p>' + richTextBody(draft.text) + '</p>',
    title: Array.from(publicSummary).slice(0, 50).join(''),
    publicSummary,
    scope: 'global',
    topic: 'general',
    status: 'published',
    requestId: draft.id,
  };
}

export const commentKey = (root: string, id: string) => root + '~' + id;
function displayText(body: string) {
  // Parse rich text as inert template content, then render only a React text node.
  const template = document.createElement('template');
  template.innerHTML = body.replace(/<br\s*\/?>|<\/p>/gi, '\n');
  return template.content.textContent?.trim() || '';
}
export function readEntry(
  row: Api.PostDetailResponse | Api.CommentResponse,
  me: string,
  people: Map<string, Person>,
): Post {
  const author = row.authorId === me ? 'me' : 'user-' + row.authorId;
  people.set(author, {
    handle: author,
    name: row.authorNickname || '社区用户',
    bio: '',
    avatar: '',
  });
  const date = new Date(row.createdAt ?? '');
  const time = Number.isNaN(date.valueOf())
    ? ''
    : date.toLocaleDateString('zh-CN', {month: 'short', day: 'numeric'});
  const root = 'postId' in row ? row.postId : null;
  const parent =
    root && 'parentCommentId' in row && row.parentCommentId
      ? commentKey(root, row.parentCommentId)
      : root;
  const summary = 'publicSummary' in row ? row.publicSummary : undefined;
  const title = 'title' in row ? row.title : undefined;
  const text = row.body ? displayText(row.body) : summary || title || '';
  return {
    id: root ? commentKey(root, row.id!) : row.id!,
    author,
    time,
    text: title && !text.startsWith(title) ? title + '\n' + text : text,
    parent: parent || undefined,
  };
}
