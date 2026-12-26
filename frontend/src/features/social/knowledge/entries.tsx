import {
  Bookmark,
  BookmarkMinus,
  ChevronRight,
  Ellipsis,
  FileText,
  Folder,
  MessageCircle,
  NotebookPen,
  PenLine,
  Trash2,
} from 'lucide-react';
import {Layout} from '@/components/layout/layout';
import {Text} from '@/components/layout/typography';
import {Button} from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import {useSocial, type Material} from '@/features/social/context';
import type {Draft} from './library';

interface EntryActionsProps {
  name: string;
  onEdit: () => void;
  onRemove: () => void;
  material?: Material;
  isBookmark?: boolean;
}

function EntryActions({
  name,
  onEdit,
  onRemove,
  material,
  isBookmark,
}: EntryActionsProps) {
  const {ask} = useSocial();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          variant="ghost"
          className="rounded-full text-muted-foreground"
          size="icon-lg"
          aria-label={name + '的更多操作'}
        >
          <Ellipsis aria-hidden className="size-5" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {material && (
          <DropdownMenuItem className="min-h-11" onSelect={() => ask(material)}>
            <MessageCircle aria-hidden />问 Apelles
          </DropdownMenuItem>
        )}
        <DropdownMenuItem className="min-h-11" onSelect={onEdit}>
          <PenLine aria-hidden />
          {!material ? '重命名' : isBookmark ? '写笔记' : '编辑与移动'}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem
          variant={isBookmark ? 'default' : 'destructive'}
          className="min-h-11"
          onSelect={onRemove}
        >
          {isBookmark ? <BookmarkMinus aria-hidden /> : <Trash2 aria-hidden />}
          {isBookmark ? '取消收藏' : '删除'}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

interface CollectionRowProps {
  name: string;
  count: number;
  onOpen: () => void;
  onEdit: () => void;
  onRemove: () => void;
}

export function CollectionRow({
  name,
  count,
  onOpen,
  onEdit,
  onRemove,
}: CollectionRowProps) {
  return (
    <Layout flow="row" className="items-center gap-1 px-3 py-2 sm:px-5">
      <Button
        variant="ghost"
        className="h-auto min-h-14 min-w-0 flex-1 justify-start gap-3 rounded-xl px-2 text-left"
        onClick={onOpen}
      >
        <Folder className="size-5" aria-hidden />
        <Text className="truncate text-[15px]">{name}</Text>
        <Text variant="meta" className="ml-auto">
          {count} 项
        </Text>
        <ChevronRight className="text-muted-foreground" aria-hidden />
      </Button>
      <EntryActions name={name} onEdit={onEdit} onRemove={onRemove} />
    </Layout>
  );
}

interface MaterialRowProps {
  item: Material;
  isBookmark: boolean;
  onOpen: () => void;
  onEdit: (draft: Draft) => void;
  onRemove: () => void;
}

const shortDate = new Intl.DateTimeFormat('zh-CN', {
  month: 'short',
  day: 'numeric',
});

export function MaterialRow({
  item,
  isBookmark,
  onOpen,
  onEdit,
  onRemove,
}: MaterialRowProps) {
  const Icon = isBookmark
    ? Bookmark
    : item.kind === 'file'
      ? FileText
      : NotebookPen;
  const type = isBookmark ? '收藏' : item.kind === 'file' ? '文件' : '笔记';
  return (
    <Layout
      as="article"
      flow="row"
      className="items-start gap-1 px-3 py-3 sm:px-5"
    >
      <Button
        variant="ghost"
        className="h-auto min-w-0 flex-1 items-start justify-start gap-3 rounded-xl p-2 text-left whitespace-normal"
        onClick={onOpen}
      >
        <Text className="mt-0.5 grid size-9 shrink-0 place-items-center rounded-xl bg-muted">
          <Icon className="size-[18px]" aria-hidden />
        </Text>
        <Text className="flex min-w-0 flex-1 flex-col gap-1">
          <Text className="truncate text-[15px]/6 font-semibold">
            {item.title}
          </Text>
          {item.text !== item.title && (
            <Text className="line-clamp-2 text-sm/5 font-normal wrap-anywhere text-body">
              {item.text}
            </Text>
          )}
          <Text variant="meta" className="truncate font-normal">
            {[
              type,
              item.author,
              item.collection,
              item.updatedAt &&
              Number.isFinite(new Date(item.updatedAt).getTime())
                ? shortDate.format(item.updatedAt)
                : null,
            ]
              .filter(Boolean)
              .join(' · ')}
          </Text>
        </Text>
      </Button>
      <EntryActions
        name={item.title}
        material={item}
        isBookmark={isBookmark}
        onEdit={() =>
          onEdit(isBookmark ? {sourceId: item.id} : {original: item})
        }
        onRemove={onRemove}
      />
    </Layout>
  );
}
