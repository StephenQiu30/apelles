import assert from 'node:assert/strict';
import {test} from 'node:test';
import {
  commentKey,
  isCommunityId,
  publicPost,
  readEntry,
  richTextBody,
} from '../src/features/social/community_content';
import {
  destination,
  socialView,
  views,
} from '../src/features/social/navigation';

test('a public summary is explicit and the title never uses protected body text', () => {
  const draft = {text: '内容 <私密> & 图例\r\n下一段', id: 'p1'};
  assert.throws(() => publicPost(draft), /公开摘要/);
  assert.throws(() => publicPost({...draft, publicSummary: '  '}), /公开摘要/);
  const label = '🌌'.repeat(51);
  const post = publicPost({...draft, publicSummary: label});
  assert.equal(post.scope, 'global');
  assert.equal(post.requestId, 'p1');
  assert.equal(post.publicSummary, label);
  assert.equal(post.title, '🌌'.repeat(50));
  assert.equal(post.body, '<p>内容 &lt;私密&gt; &amp; 图例<br>下一段</p>');
  assert.equal(richTextBody('<b>文字</b>'), '&lt;b&gt;文字&lt;/b&gt;');
});

test('a user with an official assistant nickname still has a human identity', () => {
  const people = new Map();
  const row = readEntry(
    {
      id: 'post_one',
      authorId: 'iris',
      authorNickname: 'Iris',
      title: '标题',
      publicSummary: '摘要',
    },
    'viewer',
    people,
  );
  assert.equal(row.author, 'user-iris');
  assert.equal(people.get(row.author)?.official, undefined);
  assert.equal(row.text, '标题\n摘要');
  const child = readEntry(
    {
      id: 'reply',
      authorId: 'viewer',
      postId: 'post_one',
      parentCommentId: 'comment',
    },
    'viewer',
    people,
  );
  assert.equal(child.author, 'me');
  assert.equal(child.id, commentKey('post_one', 'reply'));
  assert.equal(child.parent, commentKey('post_one', 'comment'));
});

test('community identifiers are single route segments and exclude joined comment ids', () => {
  assert.equal(isCommunityId('post_2-c'), true);
  for (const id of [
    '',
    'post~2',
    '/post',
    'p?query',
    'x#fragment',
    'a'.repeat(161),
  ])
    assert.equal(isCommunityId(id), false, id);
});

test('all seven destinations round-trip with a safe home fallback', () => {
  for (const view of views)
    assert.equal(
      socialView(
        new URL(destination(view), 'https://example.org').searchParams.get(
          'view',
        ),
      ),
      view,
    );
  assert.equal(socialView('unlisted'), 'home');
  assert.equal(socialView('constructor'), 'home');
});
