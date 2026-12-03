import { expect } from 'chai';
import type { UIParam } from '@velaux/data';

import { isShort } from '../formLayout';

const p = (jsonKey: string, uiType: string, extra: Partial<UIParam> = {}): UIParam => ({
  jsonKey,
  label: jsonKey[0].toUpperCase() + jsonKey.substring(1),
  sort: 0,
  uiType,
  ...extra,
});

describe('form layout', () => {
  describe('isShort', () => {
    it('shares a row for narrow widgets only', () => {
      expect(isShort(p('replicas', 'Number'))).to.equal(true);
      expect(isShort(p('cpu', 'CPU'))).to.equal(true);
      expect(isShort(p('queue', 'Input', { style: { colSpan: 0, optionsFrom: 'configs:x' } }))).to.equal(true);
      expect(isShort(p('cmd', 'Strings'))).to.equal(false);
      expect(isShort(p('spec', 'YAML'))).to.equal(false);
      expect(isShort(p('labels', 'KV'))).to.equal(false);
    });

    it('follows a +ui:colSpan where one is set', () => {
      expect(isShort(p('name', 'Input', { style: { colSpan: 24 } }))).to.equal(false);
      expect(isShort(p('args', 'Strings', { style: { colSpan: 12 } }))).to.equal(true);
    });

    it('keeps a map of switches on its own row', () => {
      const bools = p('gates', 'KV', { additionalParameter: p('v', 'Switch') });
      expect(isShort(bools)).to.equal(false);
    });
  });
});
