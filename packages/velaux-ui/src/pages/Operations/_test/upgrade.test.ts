import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import { markup, text } from '../../../utils/_test/render';
import { OperationView } from '../detail';
import { holding } from '../held';
import { Listed } from '../listed';
import { notDone, targetWent } from '../model';
import { Skipping } from '../skip';
import type { Operation } from '../types';
import { operation } from './operation';

const none = () => undefined;
const acts = { ask: async () => true };
const template = [
  { name: 'back-up', type: 'x', meta: { alias: 'Back up the topics' } },
  { name: 'upgrade', type: 'upgrade-target', meta: { alias: 'Upgrade the addon' } },
  { name: 'check', type: 'x', meta: { alias: 'Check the topics' } },
];

const upgrade = (rest: Partial<Operation> = {}, phases = ['failed', 'skipped', 'skipped']) => {
  const op = operation({
    template,
    steps: template.map((s, i) => ({ name: s.name, type: s.type, phase: phases[i] })),
    env: '',
    appName: undefined,
    may: ['restart', 'skip'],
    ...rest,
    status: { phase: 'Failed', message: 'the bucket is full', ...rest.status },
  } as any);
  op.metadata = { ...op.metadata, name: 'upgrade-kafka-1', namespace: 'vela-system' };
  op.spec = {
    ...op.spec,
    template: 'back-up-kafka',
    target: { kind: 'Addon', name: 'kafka' },
    upgrade: { uid: 'u', from: '1.4.0', to: '2.1.0' },
  };
  return op;
};

const words = (html: string) => text(html).replace(/\|/g, ' ').replace(/\s+/g, ' ');
const card = (op: Operation) => {
  const Held = holding(op);
  return Held ? markup(React.createElement(Held, { op, acts, onRestart: none, onSkip: none, onDue: none })) : '';
};
const view = (op: Operation) =>
  words(markup(React.createElement(OperationView, { op, acts, onRestart: none, onSkip: none, onDue: none })));
const buttons = (html: string) => Array.from(html.matchAll(/data-action="(\w+)"/g)).map((m) => m[1]);

describe('the Operation that upgrades an addon', () => {
  it('says what it is for, and is in no environment', () => {
    expect(view(upgrade()))
      .to.contain('Addon kafka')
      .and.contain('Upgrade 1.4.0 → 2.1.0')
      .and.contain('because the addon was upgraded from 1.4.0 to 2.1.0')
      .and.not.contain('Environment');
    const listed = { operations: [upgrade()], unreadable: [] };
    expect(text(markup(React.createElement(Listed, { listed, showApplication: true, empty: '' })))).to.contain(
      'upgrade-kafka-1|-|kafka|Addon|-|local|Failed'
    );
  });

  it('says the addon stays where it is, where it failed or was cancelled before the upgrade', () => {
    (['Failed', 'Cancelled'] as const).forEach((phase) => {
      const html = card(upgrade({ status: { phase } } as any));
      expect(words(html))
        .to.contain('kafka has not been upgraded')
        .and.contain('The bucket is full')
        .and.match(/It stays at 1\.4\.0 ?\. It moves to 2\.1\.0 once this Operation succeeds or is skipped\./);
      expect(buttons(html)).to.deep.equal(['restart', 'skip']);
    });
  });

  it('does not say so once the addon has moved', () => {
    const op = upgrade({ may: ['restart'] }, ['succeeded', 'succeeded', 'failed']);
    expect(targetWent(op)).to.equal(true);
    expect(words(card(op)))
      .to.contain('kafka was upgraded, but a step after it failed')
      .and.not.contain('It stays at');
    expect(buttons(card(op))).to.deep.equal(['restart']);
  });

  it('says that nothing waits for one that was dropped', () => {
    const dropped = upgrade({ dropped: true, may: [] });
    expect(words(card(dropped)))
      .to.contain('so nothing waits for this')
      .and.not.contain('It stays at');
    expect(buttons(card(dropped))).to.deep.equal([]);
    expect(card(upgrade({ dropped: true, may: [], status: { phase: 'Cancelled' } } as any))).to.equal('');
  });

  it('is skipped with what that leaves out', () => {
    expect(notDone(upgrade())).to.deep.equal(['Back up the topics', 'Check the topics']);
    expect(words(markup(React.createElement(Skipping, { op: upgrade(), sure: false, onSure: none }))))
      .to.contain('kafka moves to 2.1.0 now , without the steps that have not succeeded:')
      .and.contain('Upgrade kafka Without Them');
    const skipped = { by: 'niamh', time: '2026-12-23T13:59:00Z' };
    expect(words(card(upgrade({ status: { skipped } } as any)))).to.contain(
      'kafka moved to 2.1.0 without this Operation.'
    );
  });

  it('can be a Tenant that moves to a later version of its blueprint', () => {
    const tenant = (rest: Partial<Operation> = {}) => {
      const op = upgrade({ targetAlias: 'Acme', ...rest });
      op.spec = {
        ...op.spec,
        target: { kind: 'Tenant', name: 'acme' },
        upgrade: { uid: 'u', from: '1.0.0', to: '2.0.0' },
      };
      return op;
    };
    expect(view(tenant()))
      .to.contain('Tenant Acme')
      .and.contain('Upgrade 1.0.0 → 2.0.0')
      .and.contain('to move the Tenant from 1.0.0 to 2.0.0 of its blueprint')
      .and.not.contain('the addon was');
    expect(words(card(tenant())))
      .to.contain('Acme has not been upgraded')
      .and.contain('It stays at 1.0.0');
    expect(words(card(tenant({ dropped: true, may: [] })))).to.contain(
      'The version it is to move to has changed since'
    );
  });
});
