import {useState} from 'react';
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
import {Label} from '@/components/ui/label';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import type {CollectionAction} from './library';

interface CollectionFieldProps {
  collections: string[];
  value: string;
  onChange: (name: string) => void;
  creating: boolean;
  onCreatingChange: (value: boolean) => void;
}

export function CollectionField({
  collections,
  value,
  onChange,
  creating,
  onCreatingChange,
}: CollectionFieldProps) {
  return (
    <Layout flow="stack" className="min-w-0 gap-2">
      <Label htmlFor="collection">集合</Label>
      <Select
        value={creating ? 'new' : value ? 'folder:' + value : 'none'}
        onValueChange={(next) => {
          onCreatingChange(next === 'new');
          onChange(
            next.startsWith('folder:') ? next.slice('folder:'.length) : '',
          );
        }}
      >
        <SelectTrigger className="w-full rounded-xl" id="collection">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="none">未分类</SelectItem>
          {collections.map((name) => (
            <SelectItem
              key={name}
              value={'folder:' + name}
              className="max-w-[75vw] break-all"
            >
              {name}
            </SelectItem>
          ))}
          <SelectItem value="new">新建集合…</SelectItem>
        </SelectContent>
      </Select>
      {creating && (
        <Input
          aria-label="新集合名称"
          placeholder="新集合名称"
          className="rounded-xl"
          maxLength={36}
          value={value}
          onChange={(event) => onChange(event.target.value)}
        />
      )}
    </Layout>
  );
}

interface CollectionFormProps {
  collections: string[];
  previous?: string;
  onSave: (action: CollectionAction) => void;
}

export function CollectionForm({
  collections,
  previous,
  onSave,
}: CollectionFormProps) {
  const [input, setInput] = useState(previous ?? '');
  const name = input.trim();
  const duplicate = collections.some(
    (old) =>
      old !== previous && old.toLocaleLowerCase() === name.toLocaleLowerCase(),
  );
  const valid = name && !duplicate && name !== previous;
  return (
    <Layout
      as="form"
      flow="stack"
      className="min-w-0 gap-5"
      onSubmit={(event) => {
        event.preventDefault();
        if (valid) onSave({name, previous});
      }}
    >
      <DialogHeader>
        <DialogTitle>{previous ? '重命名集合' : '新建集合'}</DialogTitle>
        <DialogDescription className="sr-only">
          整理本机笔记与文件
        </DialogDescription>
      </DialogHeader>
      <Input
        aria-label="集合名称"
        placeholder="集合名称"
        className="rounded-xl"
        maxLength={36}
        value={input}
        onChange={(event) => setInput(event.target.value)}
        aria-invalid={duplicate}
        autoComplete="off"
      />
      {duplicate && <Text role="alert">已有同名集合</Text>}
      <DialogFooter>
        <Button type="submit" className="rounded-full" disabled={!valid}>
          {previous ? '保存' : '创建'}
        </Button>
      </DialogFooter>
    </Layout>
  );
}
