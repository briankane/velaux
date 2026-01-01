import type { UIParam } from '@velaux/data';

import { labelledOptions } from './optionLabels';

/** shownText is one value as its parameter's hints say to write it: a choice by its label, a switch in words. */
export function shownText(param: UIParam, value: any): string {
  if (value === undefined || value === null) {
    return '';
  }
  if (typeof value === 'boolean') {
    return value ? 'On' : 'Off';
  }
  const options = labelledOptions(param, param.validate?.options || []);
  const chosen = options.find((o) => String(o.value) === String(value));
  const label = chosen?.label || param.style?.optionLabels?.[String(value)];
  if (label) {
    return label;
  }
  return typeof value === 'object' ? JSON.stringify(value) : String(value);
}

export type ShownSection = { name: string; params: UIParam[] };

/** shownSections groups parameters by their +ui:section, in order, those with none first. */
export function shownSections(params: UIParam[]): ShownSection[] {
  const out: ShownSection[] = [];
  [...params]
    .sort((a, b) => a.sort - b.sort)
    .forEach((p) => {
      const name = p.style?.section || '';
      const at = out.find((s) => s.name === name);
      if (at) {
        at.params.push(p);
      } else {
        out.push({ name, params: [p] });
      }
    });
  return [...out.filter((s) => !s.name), ...out.filter((s) => s.name)];
}

/** rowsOf are a list's or a map's structs, each with the key or field that titles it. */
export function rowsOf(param: UIParam, value: any): Array<{ title: string; values: Record<string, any> }> {
  const by = param.style?.itemLabel || param.style?.rowKey || '';
  if (Array.isArray(value)) {
    return value.map((v, i) => ({ title: String((by && v?.[by]) || i + 1), values: v || {} }));
  }
  return Object.keys(value || {}).map((k) => ({ title: k, values: value[k] || {} }));
}
