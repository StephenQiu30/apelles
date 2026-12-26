import assert from 'node:assert/strict';
import {test} from 'node:test';
import {choiceLabel} from '../src/features/social/chat/restricted_mdx';
import {
  compareLines,
  comparisonPrompt,
} from '../src/features/social/chat/comparison';

test('only approved static choice references are rendered inline or as a block', () => {
  for (const separator of [' ', '\n\n']) {
    assert.equal(
      choiceLabel('选择两份资料' + separator + '<Choice ref="a1" />', 'a1'),
      '选择两份资料',
    );
  }
});

test('an unknown or executable MDX fragment cannot introduce an action', () => {
  const invalid = [
    '<Choice ref="other" />',
    '<Choice ref={id} />',
    '<Choice ref="a1" onClick="open" />',
    '<Choice ref="a1" {...props} />',
    '<Choice ref="a1" ref="a1" />',
    '<Choice ref="a1">嵌套内容</Choice>',
    '<Choice ref="a1"',
    '<Choice ref="a1" />\n\n<Choice ref="a1" />',
    '<Another ref="a1" />',
    '<script />',
    '<a href="https://example.org">跳转</a>',
    "import Menu from 'example'",
    '{1 + 1}',
    '字'.repeat(1025) + ' <Choice ref="a1" />',
  ];
  for (const value of invalid)
    assert.equal(choiceLabel('请选择\n\n' + value, 'a1'), null, value);
});

test('a comparison prompt binds to this message and never includes user-supplied markup', () => {
  const request = '请比较这两个方案 <Choice ref="wrong" />';
  for (const handle of ['apelles', 'atlas']) {
    const choice = comparisonPrompt(handle, request, 'action-123');
    assert.ok(choice);
    assert.equal(
      choiceLabel(choice.body, 'action-123'),
      '选择两份资料，对照原文。',
    );
    assert.equal(choiceLabel(choice.body, 'wrong'), null);
    assert.ok(!choice.body.includes('wrong'));
  }
  assert.equal(comparisonPrompt('iris', request, 'id'), undefined);
  assert.equal(comparisonPrompt('apelles', '你好', 'id'), undefined);
});

test('comparison shows only real trimmed lines, deduplicates and preserves their original order', () => {
  assert.deepEqual(
    compareLines(' 海边 \n\n步行\r\n海边\n拍照', '骑车\n海边\n骑车'),
    {shared: ['海边'], onlyLeft: ['步行', '拍照'], onlyRight: ['骑车']},
  );
  assert.deepEqual(compareLines('同一行', '同一行\n'), {
    shared: ['同一行'],
    onlyLeft: [],
    onlyRight: [],
  });
});
