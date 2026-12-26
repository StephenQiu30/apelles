import Link from 'next/link';
import {useState} from 'react';
import {ArrowUpRight, MessageCircle, PenLine} from 'lucide-react';
import {Layout} from '@/components/layout/layout';
import {Text} from '@/components/layout/typography';
import {Button} from '@/components/ui/button';
import {
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import {Input} from '@/components/ui/input';
import {Textarea} from '@/components/ui/textarea';
import {useSocial, type Material} from '@/features/social/context';
import {CollectionField} from './collection';
import {excerptOf, newId, type Draft} from './library';

function Source({sourceId, excerpt}: Pick<Material, 'sourceId' | 'excerpt'>) {
  const {bookmarks, materials} = useSocial();
  if (!sourceId) return null;
  const source = [...bookmarks, ...materials].find(
    (item) => item.id === sourceId,
  );
  if (!source) return <Text variant="meta">来源已移除</Text>;
  const quote = excerptOf(source, excerpt);
  return (
    <Layout flow="stack" className="min-w-0 gap-1 border-l-2 pl-3">
      <Text variant="meta" className="truncate">
        来自 {source.author ?? source.title}
      </Text>
      {excerpt && (
        <Text variant="body" className="line-clamp-3 wrap-anywhere">
          {quote || '来源已变更，摘录不可用'}
        </Text>
      )}
      {source.url?.startsWith('/?post=') && (
        <Link
          href={source.url}
          className="w-fit text-sm underline underline-offset-4"
        >
          查看原帖
        </Link>
      )}
    </Layout>
  );
}

interface EditorProps {
  draft: Draft;
  collections: string[];
  initialFolder: string;
  onDirty: () => void;
  onSave: (item: Material) => void;
}

export function MaterialEditor({
  draft,
  collections,
  initialFolder,
  onDirty,
  onSave,
}: EditorProps) {
  const {original, file} = draft;
  const [title, setTitle] = useState(original?.title ?? file?.name ?? '');
  const [text, setText] = useState(original?.text ?? file?.text ?? '');
  const [folder, setFolder] = useState(original?.collection ?? initialFolder);
  const [creating, setCreating] = useState(false);
  const duplicate =
    creating &&
    collections.some(
      (name) => name.toLocaleLowerCase() === folder.trim().toLocaleLowerCase(),
    );
  const valid =
    Boolean(text.trim()) && !duplicate && (!creating || Boolean(folder.trim()));
  const isFile = Boolean(file || original?.kind === 'file');
  const label = original
    ? isFile
      ? '整理文件'
      : '编辑笔记'
    : file
      ? '导入文件'
      : '新建笔记';
  function submit() {
    if (!valid) return;
    onSave({
      ...original,
      id: original?.id ?? newId(),
      kind: isFile ? 'file' : 'note',
      title: title.trim() || text.trim().split('\n', 1)[0].slice(0, 50),
      text,
      updatedAt: Date.now(),
      collection: folder.trim() || undefined,
      sourceId: original?.sourceId ?? draft.sourceId,
      excerpt: original?.excerpt ?? draft.excerpt,
    });
  }
  return (
    <Layout
      as="form"
      flow="stack"
      className="min-w-0 gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        submit();
      }}
    >
      <DialogHeader>
        <DialogTitle>{label}</DialogTitle>
        <DialogDescription className="sr-only">
          仅存于当前浏览器
        </DialogDescription>
      </DialogHeader>
      <Source
        sourceId={original?.sourceId ?? draft.sourceId}
        excerpt={original?.excerpt ?? draft.excerpt}
      />
      <Input
        aria-label={isFile ? '文件名' : '笔记标题'}
        className="rounded-xl"
        placeholder={isFile ? '文件名' : '标题（可选）'}
        value={title}
        onChange={(event) => {
          onDirty();
          setTitle(event.target.value);
        }}
        maxLength={160}
      />
      <Textarea
        aria-label={isFile ? '文件预览' : '笔记内容'}
        placeholder="记录你的想法…"
        className="min-h-36 max-h-[32dvh] resize-none rounded-xl"
        value={text}
        readOnly={isFile}
        onChange={(event) => {
          onDirty();
          setText(event.target.value);
        }}
        onKeyDown={(event) => {
          if (
            (event.metaKey || event.ctrlKey) &&
            event.key === 'Enter' &&
            !event.nativeEvent.isComposing
          ) {
            event.preventDefault();
            submit();
          }
        }}
      />
      <CollectionField
        collections={collections}
        value={folder}
        creating={creating}
        onCreatingChange={setCreating}
        onChange={(name) => {
          onDirty();
          setFolder(name);
        }}
      />
      {duplicate && <Text role="alert">已有同名集合，请直接选择</Text>}
      <DialogFooter>
        <Button type="submit" className="rounded-full" disabled={!valid}>
          {file ? '导入' : '保存'}
        </Button>
      </DialogFooter>
    </Layout>
  );
}

interface PreviewProps {
  item: Material;
  isBookmark: boolean;
  onEdit: (draft: Draft) => void;
}

export function MaterialPreview({item, isBookmark, onEdit}: PreviewProps) {
  const {ask} = useSocial();
  const [range, setRange] = useState<Material['excerpt']>();
  const selected = excerptOf(item, range);
  const canAnnotate = isBookmark || item.kind === 'file';
  return (
    <>
      <DialogHeader className="min-w-0">
        <DialogTitle className="line-clamp-2 wrap-anywhere">
          {item.title}
        </DialogTitle>
        <DialogDescription className="truncate">
          {item.author ?? (item.kind === 'file' ? '文件' : '笔记')}
          {item.collection && ' · ' + item.collection}
        </DialogDescription>
      </DialogHeader>
      <Source sourceId={item.sourceId} excerpt={item.excerpt} />
      <Textarea
        readOnly
        aria-label="资料正文，可选取段落"
        className="min-h-36 max-h-[42dvh] resize-none rounded-xl"
        value={item.text}
        onSelect={(event) => {
          const {selectionStart: start, selectionEnd: end} =
            event.currentTarget;
          setRange(
            start < end ? {start, end, version: item.updatedAt} : undefined,
          );
        }}
      />
      {isBookmark && item.url?.startsWith('/?post=') && (
        <Button asChild variant="link" className="w-fit px-0">
          <Link href={item.url}>
            查看原帖
            <ArrowUpRight aria-hidden />
          </Link>
        </Button>
      )}
      <DialogFooter className="grid grid-cols-2 gap-2 sm:flex">
        <Button
          className="rounded-full px-2"
          variant="outline"
          onClick={() =>
            onEdit(
              canAnnotate
                ? {sourceId: item.id, excerpt: range}
                : {original: item},
            )
          }
        >
          <PenLine aria-hidden />
          {canAnnotate ? (selected ? '摘录到笔记' : '写笔记') : '编辑笔记'}
        </Button>
        <Button
          className="rounded-full px-2"
          onClick={() =>
            ask(
              selected
                ? {
                    id: newId(),
                    title: item.title + ' · 选段',
                    text: selected,
                    sourceId: item.id,
                    excerpt: range,
                  }
                : item,
            )
          }
        >
          <MessageCircle aria-hidden />
          {selected ? '问选段' : '问 Apelles'}
        </Button>
      </DialogFooter>
    </>
  );
}
