import type { UIParam } from '@velaux/data';
import { expect } from 'chai';

import { rowsOf, shownSections, shownText } from '../shownValues';

const param = (p: Partial<UIParam>): UIParam => ({ jsonKey: 'x', label: 'X', sort: 100, uiType: 'Input', ...p });

describe('shownText', () => {
  it('writes a choice by its label', () => {
    const p = param({
      style: { colSpan: 0, optionLabels: { short: 'A Week' } },
      validate: { options: [{ label: 'short', value: 'short' }] },
    });
    expect(shownText(p, 'short')).to.equal('A Week');
    expect(shownText(p, 'other')).to.equal('other');
  });
  it('writes a switch in words, and zero as zero', () => {
    expect(shownText(param({}), false)).to.equal('Off');
    expect(shownText(param({}), 0)).to.equal('0');
    expect(shownText(param({}), undefined)).to.equal('');
  });
});

describe('shownSections', () => {
  it('groups by section in order, those with none first', () => {
    const style = (section: string) => ({ style: { colSpan: 0, section } });
    const got = shownSections([
      param({ jsonKey: 'c', sort: 102, ...style('Limits') }),
      param({ jsonKey: 'b', sort: 101 }),
      param({ jsonKey: 'a', sort: 100, ...style('Limits') }),
    ]);
    expect(got.map((s) => [s.name, s.params.map((p) => p.jsonKey)])).to.deep.equal([
      ['', ['b']],
      ['Limits', ['a', 'c']],
    ]);
  });
});

describe('rowsOf', () => {
  it('titles a row by its field, else its place, and a map by its key', () => {
    const p = param({ style: { colSpan: 0, itemLabel: 'name' } });
    expect(rowsOf(p, [{ name: 'a' }, {}]).map((r) => r.title)).to.deep.equal(['a', '2']);
    expect(rowsOf(p, { k: { v: 1 } })).to.deep.equal([{ title: 'k', values: { v: 1 } }]);
  });
});
