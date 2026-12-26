import {useMemo, useState} from 'react';
import {Layout} from '@/components/layout/layout';
import {Text} from '@/components/layout/typography';
import {Button} from '@/components/ui/button';
import {Checkbox} from '@/components/ui/checkbox';
import {Label} from '@/components/ui/label';
import {Message, MessageContent} from '@/components/ui/message';
import {
  Table,
  TableHeader,
  TableHead,
  TableRow,
  TableBody,
  TableCell,
} from '@/components/ui/table';
import {useSocial, type Material} from '../context';
import {AgentAvatar, type Agent} from '../identity';
import {choiceLabel} from './restricted_mdx';
import {examples, compareLines, type Choice, type Decision} from './comparison';
import {MaterialLink, reference} from './materials';

function Result({left, right}: {left: Material; right: Material}) {
  const {shared, onlyLeft, onlyRight} = useMemo(
    () => compareLines(left.text, right.text),
    [left.text, right.text],
  );
  return (
    <Layout flow="stack" className="gap-2" role="status">
      <Text className="font-medium">原文对照</Text>
      <Table className="w-full table-fixed">
        <TableHeader>
          <TableRow>
            {[left, right].map((item) => (
              <TableHead
                key={item.id}
                className="h-auto truncate px-2 py-2 text-sm"
              >
                {item.title}
              </TableHead>
            ))}
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow>
            {[onlyLeft, onlyRight].map((lines, index) => (
              <TableCell
                key={index}
                className="p-2 align-top text-sm/6 wrap-anywhere whitespace-pre-wrap"
              >
                <Text variant="meta" className="mb-1 block">
                  独有 {lines.length} 行
                </Text>
                {lines
                  .slice(0, 3)
                  .map((line) =>
                    line.length > 96 ? line.slice(0, 96) + '…' : line,
                  )
                  .join('\n') || '—'}
              </TableCell>
            ))}
          </TableRow>
        </TableBody>
      </Table>
      <Text variant="meta">
        相同 {shared.length} 行 · 按非空行去重，各展示前 3 行
      </Text>
      {shared.length > 0 && (
        <Text className="line-clamp-3 text-sm/6 wrap-anywhere whitespace-pre-wrap">
          {shared.slice(0, 3).join('\n')}
        </Text>
      )}
      <Layout flow="stack" className="gap-1.5">
        <MaterialLink item={left} />
        <MaterialLink item={right} />
      </Layout>
    </Layout>
  );
}

export function ComparisonMessage({
  agent,
  id,
  choice,
  initial,
  sources,
  decide,
}: {
  agent: Agent;
  id: string;
  choice: Choice;
  initial: string[];
  sources: Material[];
  decide: (result: Decision) => void;
}) {
  const {go} = useSocial();
  const label = useMemo(() => choiceLabel(choice.body, id), [choice.body, id]);
  const [checked, setChecked] = useState<string[]>(() =>
    initial
      .filter((key) => sources.some((s) => reference(s) === key))
      .slice(0, 2),
  );
  const items = sources.length >= 2 ? sources : [...sources, ...examples];
  const current = checked.filter((key) =>
    items.some((s) => reference(s) === key),
  );
  const done = choice.result;
  const resolve = (key: string) =>
    [...sources, ...examples].find((item) => reference(item) === key);
  const left = Array.isArray(done) && resolve(done[0]);
  const right = Array.isArray(done) && resolve(done[1]);
  return (
    <Message>
      <AgentAvatar handle={agent.handle} className="size-8" />
      <MessageContent className="max-w-[460px] gap-2">
        <Text variant="meta">{agent.name} · 本机演示</Text>
        {!label ? (
          <Text variant="meta">此操作不可用</Text>
        ) : done === 'dismissed' ? (
          <Text variant="meta">已取消对照</Text>
        ) : done ? (
          left && right && left.id !== right.id ? (
            <Result left={left} right={right} />
          ) : (
            <Text variant="meta">原资料已变更，无法显示对照</Text>
          )
        ) : (
          <>
            <Text as="p" className="text-[15px]/6">
              {label}
            </Text>
            <Layout
              flow="stack"
              role="group"
              aria-label="对照资料"
              className="max-h-52 overflow-y-auto rounded-2xl border p-1"
            >
              {items.map((item) => {
                const key = reference(item);
                const active = current.includes(key);
                return (
                  <Label
                    key={key}
                    className="min-h-11 cursor-pointer gap-2 rounded-xl px-3 py-2 hover:bg-muted"
                  >
                    <Checkbox
                      checked={active}
                      disabled={!active && current.length >= 2}
                      onCheckedChange={(on) =>
                        setChecked(
                          on
                            ? [...current, key]
                            : current.filter((v) => v !== key),
                        )
                      }
                    />
                    <Text className="min-w-0 flex-1 truncate">
                      {item.title}
                    </Text>
                    {examples.includes(item) && (
                      <Text variant="meta">示例</Text>
                    )}
                  </Label>
                );
              })}
            </Layout>
            <Layout flow="row" className="flex-wrap items-center gap-1">
              <Button
                className="rounded-full"
                disabled={current.length !== 2}
                onClick={() => decide([current[0], current[1]])}
              >
                比较
              </Button>
              <Button
                className="rounded-full"
                variant="ghost"
                onClick={() => decide('dismissed')}
              >
                取消
              </Button>
              {sources.length < 2 && (
                <Button
                  variant="link"
                  className="px-2 text-xs"
                  onClick={() => go('knowledge')}
                >
                  添加资料
                </Button>
              )}
            </Layout>
          </>
        )}
      </MessageContent>
    </Message>
  );
}
