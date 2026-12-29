// How the studio edits a step's if. One that is exactly one $( ) expression is
// a CEL condition, which must give a bool; any other if is CUE, as it always was,
// a "$(" inside a CUE string included.

import type { ExpressionVariable, Suggestion } from '../../extends/ExpressionEditor/completion';
import { expressionSpans, openExpression } from '../../extends/ExpressionEditor/completion';

export type ConditionMode = 'cue' | 'expression';

// isCondition reports whether an if is a $( ) condition: one expression, the
// whole of the value once trimmed.
export function isCondition(value?: string): boolean {
  const text = (value || '').trim();
  // An unclosed expression runs to the end of the text, whatever follows it, so
  // a closed one is told apart by ending in the same place with a space added.
  const spans = expressionSpans(`${text} `);
  return spans.length === 1 && spans[0][0] === 0 && spans[0][1] === text.length;
}

// conditionMode is the editor an if opens in.
export function conditionMode(value?: string): ConditionMode {
  return isCondition(value) ? 'expression' : 'cue';
}

// switchCondition is the if as the other editor starts it: an empty if starts an
// expression as $( ), and leaving an expression that is still empty clears it.
// Anything else is kept as written, for the editor to judge.
export function switchCondition(value: string | undefined, to: ConditionMode): string {
  const text = (value || '').trim();
  if (to === 'expression' && text === '') {
    return '$()';
  }
  if (to === 'cue' && text === '$()') {
    return '';
  }
  return value || '';
}

type Step = {
  name: string;
  type?: string;
  if?: string;
  properties?: any;
  forEach?: unknown;
  dependsOn?: string[];
  subSteps?: Step[];
};

// StepProblem is why the server would refuse the if of a step.
export type StepProblem = { step: string; message: string };

export const problemOf = (problems: StepProblem[], step?: string) => problems.find((p) => p.step === step)?.message;

const named = (s: Step) => [s.name, ...(s.subSteps || []).map((x) => x.name)];

// readableSteps is the steps whose status the if of stepName can read: those before it, or in a DAG any that
// does not wait for it. The steps of a
// group run together, so each can read those written before it.
export function readableSteps(steps: Step[], stepName?: string, mode?: string): string[] {
  if (mode === 'DAG' && !steps.some((s) => (s.subSteps || []).some((x) => x.name === stepName))) {
    const waits = new Set([stepName]);
    steps.forEach(() => steps.filter((s) => s.dependsOn?.some((d) => waits.has(d))).forEach((s) => waits.add(s.name)));
    return steps.filter((s) => !waits.has(s.name)).flatMap(named);
  }
  const out: string[] = [];
  for (const s of steps) {
    if (s.name === stepName) {
      break;
    }
    const at = (s.subSteps || []).findIndex((x) => x.name === stepName);
    if (at >= 0) {
      out.push(...(s.subSteps || []).slice(0, at).map((x) => x.name));
      break;
    }
    out.push(...named(s));
  }
  return out;
}

// stepsToCheck is steps with the if of stepName as it is being written, and of their properties only what gives a step
// another name. A stepName that is none of them is a step being added.
export function stepsToCheck(steps: Step[], stepName?: string, cond?: string): Step[] {
  let found = false;
  const bare = (s: Step): Step => {
    let given = s.properties;
    if (typeof given === 'string') {
      try {
        given = JSON.parse(given);
      } catch {
        given = undefined;
      }
    }
    const names = Object.fromEntries(
      ['name', 'component'].filter((k) => typeof given?.[k] === 'string').map((k) => [k, given[k]])
    );
    const own = !!stepName && s.name === stepName;
    found = found || own;
    const when = own ? cond : s.if;
    return {
      name: s.name,
      type: s.type || '',
      ...(when ? { if: when } : {}),
      ...(Object.keys(names).length ? { properties: names } : {}),
      ...(s.dependsOn?.length ? { dependsOn: s.dependsOn } : {}),
      ...(s.forEach ? { forEach: {} } : {}),
      ...(s.subSteps?.length ? { subSteps: s.subSteps.map(bare) } : {}),
    };
  };
  const out = steps.map(bare);
  return found || !stepName ? out : [...out, bare({ name: stepName })];
}

// unfinished is whether an if stops where more has to follow, as it does while it is typed.
export const unfinished = (value: string) => /[.([=!&|<>]\s*$/.test(value);

const facts: Array<[string, string, string]> = [
  ['failed', 'bool', 'Whether it failed'],
  ['succeeded', 'bool', 'Whether it succeeded'],
  ['skipped', 'bool', 'Whether it was skipped'],
  ['timeout', 'bool', 'Whether it ran out of time'],
  ['failedAfterRetries', 'bool', 'Whether it failed every time it was tried'],
  ['terminate', 'bool', 'Whether somebody terminated it'],
  ['phase', 'string', 'Such as "succeeded" or "failed"'],
  ['message', 'string', 'What it said'],
  ['reason', 'string', 'Why it is in its phase'],
];
const phases = ['succeeded', 'failed', 'skipped', 'running', 'suspending', 'pending'];
const identifier = /^[A-Za-z_]\w*$/;
const field = (label: string, detail?: string, documentation?: string): Suggestion => ({
  label,
  kind: 'field',
  detail,
  documentation,
  insertText: label,
});

// suggestCondition is what may come next in an if written as CUE, where before is what is before the cursor and steps are those
// it can read. filled is what $( ) can read where KubeVela fills it in before the steps run, as it does in a plane.
export function suggestCondition(
  before: string,
  steps: string[],
  filled?: ExpressionVariable[]
): { items: Suggestion[]; replace: number } {
  const start = openExpression(before);
  if (start !== undefined && !filled) {
    return { items: [], replace: 0 };
  }
  if (start !== undefined) {
    const path = before.substring(start).split('.');
    const partial = path.pop() || '';
    const level = path.reduce<ExpressionVariable[] | undefined>(
      (vars, name) => vars?.find((v) => v.name === name)?.children,
      filled
    );
    return { items: (level || []).map((v) => field(v.name, v.type, v.description)), replace: partial.length };
  }
  const phase = /\.phase\s*[=!]=\s*"(\w*)$/.exec(before);
  if (phase) {
    return { items: phases.map((p) => field(p)), replace: phase[1].length };
  }
  if ((before.replace(/\\./g, '').match(/"/g) || []).length % 2) {
    return { items: [], replace: 0 };
  }
  const fact = /(?:^|[^\w.])status(?:\.[A-Za-z_]\w*|\["[^"]*"\])\.(\w*)$/.exec(before);
  if (fact) {
    return { items: facts.map((f) => field(...f)), replace: fact[1].length };
  }
  const step = /(?:^|[^\w.])status\.(\w*)$/.exec(before);
  if (step) {
    return {
      items: steps.map((name) =>
        identifier.test(name)
          ? field(name, 'step')
          : { ...field(name, 'step'), insertText: `["${name}"]`, replaceBefore: 1 }
      ),
      replace: step[1].length,
    };
  }
  const top = /(?:^|[\s!(&|])([A-Za-z_]\w*)?$/.exec(before);
  if (!top) {
    return { items: [], replace: 0 };
  }
  const partial = top[1] || '';
  const items: Suggestion[] = [];
  if (before.trim() === partial) {
    items.push(field('always', undefined, 'Runs whatever happened before it'));
  }
  if (steps.length) {
    items.push(field('status', 'object', 'How the steps that can run before this one went'));
    items.push(
      ...steps.map((name) => field(`status${identifier.test(name) ? `.${name}` : `["${name}"]`}.failed`, 'bool'))
    );
  }
  if (filled) {
    items.push({
      label: '"$( )"',
      kind: 'snippet',
      documentation: 'A value filled in for each cluster',
      insertText: '"\\$(${1})" == "${2}"',
      snippet: true,
    });
  }
  return { items, replace: partial.length };
}
