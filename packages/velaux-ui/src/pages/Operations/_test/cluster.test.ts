import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import { markup, text } from '../../../utils/_test/render';
import { OperationView } from '../detail';
import { movedTo } from '../state';
import type { Operation } from '../types';
import { operation } from './operation';

const none = () => undefined;
const view = (spec: Partial<Operation['spec']>, step: string, rest: Partial<Operation> = {}) => {
  const op = operation({
    template: [
      { name: 'first', type: 'x' },
      { name: 'change', type: step },
    ],
    steps: [
      { name: 'first', type: 'x', phase: 'failed' },
      { name: 'change', type: step, phase: 'skipped' },
    ],
    env: '',
    appName: undefined,
    on: { of: 'clusters', name: 'eu' },
    may: ['restart', 'skip'],
    ...rest,
    status: { phase: 'Failed', message: 'the bucket is full' },
  } as any);
  op.spec = { ...op.spec, clusters: ['eu'], target: { kind: 'Cluster', name: 'eu' }, ...spec };
  return text(
    markup(
      React.createElement(OperationView, {
        op,
        acts: { ask: async () => true },
        onRestart: none,
        onSkip: none,
        onDue: none,
      } as any)
    )
  )
    .replace(/\|/g, ' ')
    .replace(/\s+/g, ' ');
};

describe('the Operation of a cluster', () => {
  it('that upgrades it says what it is for, and that the cluster stays', () => {
    expect(view({ upgrade: { uid: 'u', from: '1.0.0', to: '2.0.0' } }, 'upgrade-target'))
      .to.contain('to move the cluster from 1.0.0 to 2.0.0 of its blueprint')
      .and.contain('eu has not been upgraded')
      .and.contain('It stays at 1.0.0. It moves to 2.0.0 once this Operation succeeds or is skipped.')
      .and.not.contain('addon');
  });

  it('that upgrades it says when nothing waits for it', () => {
    expect(view({ upgrade: { uid: 'u', from: '1.0.0', to: '2.0.0' } }, 'upgrade-target', { dropped: true })).to.contain(
      'The version it is to move to has changed since, so nothing waits for this.'
    );
  });

  it('that removes it says that the cluster is as it was', () => {
    expect(view({ removal: { uid: 'u' } }, 'remove-target'))
      .to.contain('because the cluster was deleted')
      .and.contain('eu has not been removed')
      .and.contain('The cluster is as it was. It goes once this Operation succeeds or is skipped.')
      .and.not.contain('People can still use it');
  });

  it('is among all Operations once the cluster has gone', () => {
    const on = { of: 'clusters', name: 'eu' } as const;
    const page = { on, operationEnv: '', operationName: 'remove-eu-1' };
    expect(movedTo(page, { code: 34001 })).to.eql('/operations/-/remove-eu-1');
    [undefined, {}, { code: 403 }, { code: 33001 }].forEach((f) => expect(movedTo(page, f)).to.eql(undefined));
  });
});
