import type { Tone } from '../../components/StatusBadge';
import { parentOf, state } from './model';
import type { Operation } from './types';

// Folded is an Operation with those its steps started.
export type Folded = { op: Operation; children: Folded[] };

export const keyOf = (op: Operation) => `${op.metadata.namespace}/${op.metadata.name}`;

// folded puts each Operation under the one that started it, both in the order given. One whose parent is not in the list
// stands by itself.
export function folded(operations: Operation[]): Folded[] {
  const all = new Map(operations.map((op) => [keyOf(op), { op, children: [] } as Folded]));
  const top: Folded[] = [];
  all.forEach((row) => {
    const parent = parentOf(row.op);
    const over = parent && all.get(`${row.op.metadata.namespace}/${parent.name}`);
    const same = over && (!parent?.uid || !over.op.metadata.uid || parent.uid === over.op.metadata.uid);
    (over && same ? over.children : top).push(row);
  });
  return top;
}

// matching are the rows a filter asks for, in the order of the list, each with all it started. One under a row that is asked
// for stays there.
export function matching(operations: Operation[], is: (op: Operation) => boolean): Folded[] {
  const pick = (rows: Folded[]): Folded[] => rows.flatMap((r) => (is(r.op) ? [r] : pick(r.children)));
  const picked = new Map(pick(folded(operations)).map((r) => [r.op, r]));
  return operations.flatMap((op) => picked.get(op) || []);
}

// The states from the worst: what went wrong, then what waits for somebody, then what is not over.
const order = [
  'Failed',
  'Needs Checking',
  'Waiting for Approval',
  'Ready to Start',
  'Suspended',
  'Cancelled',
  'Starting Soon',
  'Running',
  'Pending',
  'Succeeded',
];

export type Inside = { count: number; worst: number; tone: Tone; label: string };

// inside sums up all that row started, those further down too: how many there are, the worst state, and how many are in it.
export function inside(row: Folded): Inside | undefined {
  const under = (r: Folded): Operation[] => r.children.flatMap((c) => [c.op, ...under(c)]);
  const states = under(row).map(state);
  const label = order.find((l) => states.some((s) => s.label === l));
  const worst = states.filter((s) => s.label === label);
  return worst.length ? { count: states.length, worst: worst.length, ...worst[0] } : undefined;
}

export type Row = Folded & { depth: number };

// rowsOf are the rows to show: those at the top, and what is under each open one.
export const rowsOf = (rows: Folded[], open: Set<string>, depth = 0): Row[] =>
  rows.flatMap((row) => [
    { ...row, depth },
    ...(open.has(keyOf(row.op)) ? rowsOf(row.children, open, depth + 1) : []),
  ]);
