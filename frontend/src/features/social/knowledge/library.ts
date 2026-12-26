import type {Material} from '@/features/social/context';

export interface CollectionAction {
  name: string;
  previous?: string;
}

export interface Draft {
  original?: Material;
  sourceId?: string;
  excerpt?: Material['excerpt'];
  file?: {name: string; text: string};
}

export function newId() {
  return 'material-' + crypto.getRandomValues(new Uint32Array(4)).join('-');
}

export function excerptOf(
  source: Material | undefined,
  range: Material['excerpt'],
) {
  if (!source || !range || source.updatedAt !== range.version) return '';
  if (
    !Number.isInteger(range.start) ||
    !Number.isInteger(range.end) ||
    range.start < 0 ||
    range.end > source.text.length ||
    range.start >= range.end
  ) {
    return '';
  }
  return source.text.slice(range.start, range.end);
}

export function matches(item: Material, query: string) {
  return [item.title, item.author, item.text, item.collection].some((field) =>
    field?.toLocaleLowerCase().includes(query),
  );
}

export async function readTextFile(file: File) {
  if (!/\.(md|txt|markdown)$/i.test(file.name)) {
    throw new Error('请选择 TXT 或 Markdown 文件');
  }
  if (file.size > 256 * 1024) throw new Error('单个文件不能超过 256 KB');
  const data = await file.arrayBuffer();
  let text: string;
  try {
    text = new TextDecoder('utf-8', {fatal: true}).decode(data);
  } catch {
    throw new Error('请将文件另存为 UTF-8 文本后重试');
  }
  if (text.includes('\0')) throw new Error('请选择纯文本文件');
  if (!text.trim()) throw new Error('文件为空');
  return {name: file.name, text: text.replace(/\r\n?/g, '\n')};
}
