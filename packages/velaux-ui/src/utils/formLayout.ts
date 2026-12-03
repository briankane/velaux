// How a generated form lays out its fields.

import type { UIParam } from '@velaux/data';

import { isSwitchMap } from './switchMap';

// shortTypes are the widgets narrow enough to share a row with others.
const shortTypes = [
  'Input',
  'Number',
  'Select',
  'Switch',
  'Password',
  'Suggest',
  'CPU',
  'Memory',
  'CPUNumber',
  'MemoryNumber',
  'DiskNumber',
  'Duration',
  'Cron',
  'SecretSelect',
  'SecretKeySelect',
  'ClusterSelect',
  'ComponentSelect',
  'PolicySelect',
];

// isShort reports whether a param shares its row: a narrow widget, or any
// widget whose +ui:colSpan asks for less than the whole row. A colSpan of 24
// keeps a narrow widget on a row of its own.
export function isShort(param: UIParam): boolean {
  const span = param.style?.colSpan;
  if (span) {
    return span < 24;
  }
  if (isSwitchMap(param)) {
    return false;
  }
  return shortTypes.includes(param.uiType) || !!param.style?.optionsFrom;
}
