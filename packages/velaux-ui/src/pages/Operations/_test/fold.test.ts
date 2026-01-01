import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import { markup, text } from '../../../utils/_test/render';
import { folded, inside, matching, rowsOf } from '../fold';
import type { Folded } from '../fold';
import { OperationList } from '../list';
import type { Operation } from '../types';

import { operation } from './operation';

const run = (name: string, phase: Operation['status']['phase'], parent?: string, more: Partial<Operation> = {}) =>
  operation({
    metadata: {
      name,
      namespace: 'payments',
      creationTimestamp: '2026-12-23T10:00:00Z',
      ownerReferences: parent ? [{ kind: 'Operation', name: parent, controller: true }] : undefined,
    },
    status: { phase },
    ...more,
  });

type Names = Array<string | [string, Names]>;
const names = (rows: Folded[]): Names =>
  rows.map((r) => (r.children.length ? [r.op.metadata.name, names(r.children)] : r.op.metadata.name));

describe('Operations another one started', () => {
  const failed = run('part-2', 'Failed', 'all-1');
  const ops = [
    run('other', 'Running'),
    run('piece', 'Succeeded', 'part-1'),
    failed,
    run('part-1', 'Succeeded', 'all-1'),
    run('all-1', 'Running'),
  ];

  it('are under it, however deep, in the order of the list', () => {
    expect(names(folded(ops))).to.deep.equal(['other', ['all-1', ['part-2', ['part-1', ['piece']]]]]);
  });

  it('have a row of their own where it is not in the list', () => {
    expect(names(folded([failed]))).to.deep.equal(['part-2']);
    expect(names(folded(ops.filter((o) => o.metadata.name !== 'all-1')))).to.deep.equal([
      'other',
      'part-2',
      ['part-1', ['piece']],
    ]);
  });

  it('are not under one of the same name elsewhere, or that only shares the name of what started them', () => {
    const elsewhere = run('all-1', 'Running');
    elsewhere.metadata.namespace = 'orders';
    expect(names(folded([failed, elsewhere]))).to.deep.equal(['part-2', 'all-1']);
    const old = run('part-1', 'Succeeded', 'all-1');
    old.metadata.ownerReferences = [{ kind: 'Operation', name: 'all-1', controller: true, uid: 'old' }];
    const later = run('all-1', 'Running');
    later.metadata.uid = 'new';
    expect(names(folded([old, later]))).to.deep.equal(['part-1', 'all-1']);
  });

  it('are counted with the worst of them, those further down too', () => {
    const under = (...phases: Array<Operation['status']['phase']>) =>
      inside(folded([run('all', 'Running'), ...phases.map((p, i) => run(`c${i}`, p, 'all'))])[0]);
    expect(under()).to.equal(undefined);
    expect(under('Succeeded', 'Succeeded')).to.deep.equal({ count: 2, worst: 2, tone: 'healthy', label: 'Succeeded' });
    expect(under('Succeeded', 'Running', 'Failed', 'Suspended')).to.include({ count: 4, worst: 1, label: 'Failed' });
    expect(under('Running', 'Suspended', 'Pending')?.label).to.equal('Ready to Start');
    expect(under('Running', 'Pending', 'Cancelled')?.label).to.equal('Cancelled');
    expect(under('Running', 'Pending', 'Succeeded')?.label).to.equal('Running');
    expect(under('Pending', 'Succeeded')?.label).to.equal('Pending');
    const deep = folded([run('a', 'Running'), run('b', 'Running', 'a'), run('c', 'Failed', 'b')])[0];
    expect(inside(deep)).to.include({ count: 2, worst: 1, label: 'Failed' });
  });

  it('stand by themselves where a filter asks only for them, and stay with all the others under one it asks for', () => {
    const by = (phase: string, list = ops) => matching(list, (o) => o.status.phase === phase);
    expect(names(by('Failed'))).to.deep.equal(['part-2']);
    expect(names(by('Succeeded'))).to.deep.equal([['part-1', ['piece']]]);
    const all = by('Running')[1];
    expect(names([all])).to.deep.equal([['all-1', ['part-2', ['part-1', ['piece']]]]]);
    expect(inside(all)).to.include({ count: 3, worst: 1, label: 'Failed' });
    const later = [failed, run('newer', 'Failed'), run('all-1', 'Running')];
    expect(names(by('Failed', later))).to.deep.equal(['part-2', 'newer']);
    expect(by('Cancelled')).to.deep.equal([]);
  });

  it('are folded until it is opened', () => {
    const all = folded(ops);
    const shown = (...open: string[]) => rowsOf(all, new Set(open.map((n) => `payments/${n}`)));
    expect(shown().map((r) => r.op.metadata.name)).to.deep.equal(['other', 'all-1']);
    expect(shown('all-1', 'part-1').map((r) => [r.op.metadata.name, r.depth])).to.deep.equal([
      ['other', 0],
      ['all-1', 0],
      ['part-2', 1],
      ['part-1', 1],
      ['piece', 2],
    ]);
    expect(shown('part-1')).to.have.length(2);
  });

  it('are told of on its row', () => {
    const html = markup(React.createElement(OperationList, { rows: folded(ops) }));
    expect(text(html)).to.contain('3 runs inside, 1 Failed');
    expect(html).to.contain('aria-expanded="false"').and.not.contain('data-op="part-1"');
    expect(text(markup(React.createElement(OperationList, { rows: folded([run('all', 'Running'), run('c', 'Running', 'all')]) })))).to.contain('1 run inside, Running');
    expect(markup(React.createElement(OperationList, { rows: folded([run('alone', 'Running')]) }))).not.to.contain('aria-expanded');
  });
});
