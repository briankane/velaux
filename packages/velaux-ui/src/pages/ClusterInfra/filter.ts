import type { ExpressionVariable, Suggested, Suggestion } from '../../extends/ExpressionEditor/completion';
import { openExpression, suggest } from '../../extends/ExpressionEditor/completion';
import { variable } from './edits';

const metadata = variable('metadata', 'object', undefined, [
  variable('name', 'string'),
  variable('namespace', 'string'),
  variable('labels', 'object'),
  variable('annotations', 'object'),
  variable('generation', 'int', 'Goes up each time its spec changes'),
  variable('creationTimestamp', 'string'),
  variable('deletionTimestamp', 'string', 'Only while it is being deleted'),
]);

const resource = (kind?: string) => [
  variable('apiVersion', 'string'),
  variable('kind', 'string'),
  metadata,
  ...(kind === 'ConfigMap'
    ? [variable('data', 'object'), variable('binaryData', 'object')]
    : [variable('spec', 'object'), variable('status', 'object')]),
];

const schedule = [
  variable('schedule', 'string'),
  variable('timeZone', 'string', 'Only where one is set'),
  variable('timeFired', 'string'),
];

// eventVariables is what the filter of a trigger reads: the event that its source sends, and nothing of the plane.
export const eventVariables = (type: string, kind?: string): ExpressionVariable[] => [
  variable(
    'context',
    'object',
    'The event',
    type === 'resource-watcher'
      ? [
          variable('data', 'object', 'The resource', resource(kind)),
          variable('event', 'object', undefined, [
            variable('type', 'string', 'create, update or delete'),
            variable('cluster', 'string'),
          ]),
          variable('changed', 'object', 'The fields that changed. Only for an update', resource(kind)),
          variable('old', 'object', 'The resource before the change. Only for an update', resource(kind)),
          variable('timestamp', 'string'),
          variable('sourceType', 'string'),
        ]
      : [
          variable('data', 'object', 'The schedule, and when it fired', schedule),
          variable('event', 'object', undefined, schedule),
          variable('timestamp', 'string'),
          variable('sourceType', 'string'),
        ]
  ),
];

const field = (label: string, v?: ExpressionVariable): Suggestion => ({
  label,
  kind: 'field',
  detail: v?.type,
  documentation: v?.description,
  insertText: label,
});

// suggestFilter is what may come next in a filter, which is CUE, or CEL where all of it is one $( ).
export function suggestFilter(before: string, variables: ExpressionVariable[]): Suggested {
  if (openExpression(before) !== undefined) {
    return /^\s*\$\(/.test(before)
      ? suggest(before, { enabled: true, optedIn: true, surface: '', variables })
      : { items: [], replace: 0 };
  }
  const [context] = variables;
  const watched = !!context.children?.some((v) => v.name === 'changed');
  const event = /\bcontext\.event\.type\s*[=!]=\s*"(\w*)$/.exec(before);
  if (event && watched) {
    return { items: ['create', 'update', 'delete'].map((e) => field(e)), replace: event[1].length };
  }
  if ((before.replace(/\\./g, '').match(/"/g) || []).length % 2) {
    return { items: [], replace: 0 };
  }
  const path = /(?:^|[^\w.])(context(?:\.\w+)*)\.(\w*)$/.exec(before);
  if (path) {
    const level = path[1]
      .split('.')
      .reduce<ExpressionVariable[] | undefined>(
        (vars, name) => vars?.find((v) => v.name === name)?.children,
        variables
      );
    return { items: (level || []).map((v) => field(v.name, v)), replace: path[2].length };
  }
  const top = /(?:^|[\s!(&|])([A-Za-z_]\w*|\$)?$/.exec(before);
  if (!top) {
    return { items: [], replace: 0 };
  }
  const partial = top[1] || '';
  const first = before.trim() === partial;
  const items = [field('context', context), field('context.data', context.children?.[0])];
  if (watched) {
    items.push(field('context.event.type', { name: '', type: 'string', description: 'create, update or delete' }));
  }
  if (first) {
    items.push({
      label: '$( )',
      kind: 'snippet',
      documentation: 'A CEL expression that is true or false',
      insertText: '\\$(${1})',
      snippet: true,
    });
  }
  return { items, replace: partial.length };
}
