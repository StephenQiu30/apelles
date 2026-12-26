import assert from 'node:assert/strict';
import {test} from 'node:test';
import {
  excerptOf,
  matches,
  readTextFile,
} from '../src/features/social/knowledge/library';

const source = {
  id: 'post-001',
  title: '摄影',
  author: 'Alex',
  text: '星芒\n夜景',
  collection: '周末',
  updatedAt: 100,
};

test('excerpts can only be resolved against the original material revision', () => {
  const range = {start: 3, end: 5, version: 100};
  assert.equal(excerptOf(source, range), '夜景');
  assert.equal(excerptOf(undefined, range), '');
  assert.equal(excerptOf({...source, updatedAt: 101}, range), '');
  assert.equal(excerptOf(source, undefined), '');
  assert.equal(excerptOf(source, {...range, start: -1}), '');
  assert.equal(excerptOf(source, {...range, end: 6}), '');
  assert.equal(excerptOf(source, {...range, start: 5}), '');
  assert.equal(excerptOf(source, {...range, start: 2.5}), '');
});

test('library searches match the author, title, body and collection', () => {
  for (const term of ['alex', '摄影', '星芒', '周末']) {
    assert.equal(matches(source, term), true);
  }
  assert.equal(matches(source, '山川'), false);
});

test('UTF-8 text imports retain names and normalize line endings for selections', async () => {
  const markdown = new File(['# 笔记\r\n正文'], '摘要.md');
  assert.deepEqual(await readTextFile(markdown), {
    name: '摘要.md',
    text: '# 笔记\n正文',
  });
  const plain = new File(['日光'], '摄影.TXT');
  assert.equal((await readTextFile(plain)).text, '日光');
  const sizeLimit = new File(['a'.repeat(256 * 1024)], '笔记.markdown');
  assert.equal((await readTextFile(sizeLimit)).text.length, 256 * 1024);
});

test('unsupported, empty, binary, malformed and oversized files are refused', async () => {
  await assert.rejects(readTextFile(new File(['x'], '图片.png')), /TXT/);
  await assert.rejects(readTextFile(new File(['  '], '空.md')), /为空/);
  await assert.rejects(readTextFile(new File(['\0'], '二进制.txt')), /纯文本/);
  await assert.rejects(
    readTextFile(new File([new Uint8Array([255])], '编码.txt')),
    /UTF-8/,
  );
  await assert.rejects(
    readTextFile(new File(['x'.repeat(256 * 1024 + 1)], '过长.txt')),
    /256 KB/,
  );
});
