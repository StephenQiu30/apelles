import {unified} from 'unified';
import remarkParse from 'remark-parse';
import remarkMdx from 'remark-mdx';

const parser = unified().use(remarkParse).use(remarkMdx).freeze();

// Parse, never evaluate. One plain label followed by one known reference.
export function choiceLabel(body: string, actionId: string): string | null {
  if (
    typeof body !== 'string' ||
    body.length > 1024 ||
    !/^[a-zA-Z0-9_-]{1,80}$/.test(actionId)
  )
    return null;
  try {
    const tree = parser.parse(body);
    const nodes = tree.children.flatMap((node) =>
      node.type === 'paragraph' ? [...node.children] : [node],
    );
    if (nodes.length !== 2) return null;
    const [text, tag] = nodes;
    if (
      text.type !== 'text' ||
      !text.value.trim() ||
      (tag.type !== 'mdxJsxFlowElement' && tag.type !== 'mdxJsxTextElement') ||
      tag.name !== 'Choice' ||
      tag.children.length ||
      tag.attributes.length !== 1
    )
      return null;
    const attr = tag.attributes[0];
    if (
      attr.type !== 'mdxJsxAttribute' ||
      attr.name !== 'ref' ||
      attr.value !== actionId
    )
      return null;
    return text.value.trim();
  } catch {
    return null;
  }
}
