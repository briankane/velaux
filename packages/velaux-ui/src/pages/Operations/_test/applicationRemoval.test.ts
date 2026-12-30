import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import type { ApplicationRemoval, ApplicationRemovalHook } from '@velaux/data';

import { markup, text } from '../../../utils/_test/render';
import { ApplicationHeld, RecycleApplication } from '../../ApplicationStatus/removal';
import { OperationView } from '../detail';
import { inNoEnvironment } from '../model';
import { movedTo } from '../state';
import type { Operation } from '../types';
import { operation } from './operation';

const none = () => undefined;
const removal = (rest: Partial<ApplicationRemoval> = {}): ApplicationRemoval => ({
  state: 'Failed',
  deleted: new Date(Date.now() - 40 * 60 * 1000).toISOString(),
  operation: 'remove-payments-1',
  canOpen: true,
  ...rest,
});
const held = (r?: ApplicationRemoval) =>
  markup(React.createElement(ApplicationHeld, { name: 'payments', env: 'prod', removal: r }));
const recycle = (hook?: ApplicationRemovalHook, fromCluster = false) =>
  text(markup(React.createElement(RecycleApplication, { name: 'payments', fromCluster, hook })));

describe('an application that is being recycled', () => {
  it('says beforehand what runs first, and what becomes of the application if that fails', () => {
    expect(recycle({ template: 'last-backup', step: 'Remove the application' }))
      .to.contain('last-backup|runs first.')
      .and.contain('Remove the application')
      .and.contain('payments|keeps running.');
    expect(recycle()).to.equal('Are you sure you want to recycle the application from this environment?');
    expect(recycle(undefined, true)).to.contain('this application will be deleted');
  });

  it('leads to its Operation, in its own environment', () => {
    const html = held(removal());
    expect(html).to.contain('href="/applications/payments/operations/prod/remove-payments-1"');
    expect(text(html)).to.contain('payments|is being recycled, and its Operation failed|Recycled|40m ago');
    expect(text(html)).to.contain('Everything it runs is still up.');
  });

  it('says what it waits for, and nothing once it goes', () => {
    expect(text(held(removal({ state: 'Running' }))))
      .to.contain('until its Operation lets it go')
      .and.not.contain('failed');
    expect(
      text(
        held(removal({ state: 'Waiting', operation: undefined, reason: 'waits for Operation shop/restore to be over' }))
      )
    )
      .to.contain('Waits for Operation shop/restore to be over.')
      .and.not.contain('Open Operation');
    expect([held(removal({ state: 'Going' })), held()]).to.deep.equal(['', '']);
  });
});

describe('the Operation that removes an application', () => {
  const op = (kind: 'Application' | 'Component' | 'Addon' | 'Tenant'): Operation => {
    const one = operation({
      template: [{ name: 'remove', type: 'remove-target' }],
      steps: [{ name: 'remove', type: 'remove-target', phase: 'pending' }],
      status: { phase: 'Failed', message: 'the backup failed in spoke' },
      may: ['restart', 'skip'],
    });
    one.spec = { ...one.spec, target: { kind, name: 'payments' }, removal: { uid: 'u' } };
    return one;
  };

  it('is in its environment, and an addon or a Tenant is in none', () => {
    expect((['Application', 'Component', 'Addon', 'Tenant'] as const).map((k) => inNoEnvironment(op(k)))).to.deep.equal(
      [false, false, true, true]
    );
  });

  it('stays readable once its application has gone', () => {
    const at = { operationEnv: 'prod', operationName: 'remove-payments-1' };
    const page = { appName: 'payments', ...at };
    expect([10012, 33001].map((code) => movedTo(page, { code }))).to.deep.equal(
      Array(2).fill('/operations/prod/remove-payments-1')
    );
    expect([
      movedTo(page),
      movedTo(page, {}),
      movedTo(page, { code: 403 }),
      movedTo(at, { code: 33001 }),
    ]).to.deep.equal(Array(4).fill(undefined));
  });

  it('says that everything still runs, and offers to restart or skip it', () => {
    const view = (o: Operation) =>
      markup(
        React.createElement(OperationView, {
          op: o,
          acts: { ask: async () => true },
          onRestart: none,
          onSkip: none,
          onDue: none,
        })
      );
    const page = text(view(op('Application')));
    expect(page)
      .to.contain('payments|has not been removed')
      .and.contain('Everything it runs is still up.')
      .and.contain('because the Application was deleted')
      .and.contain('Environment|prod');
    expect(view(op('Application')))
      .to.contain('data-action="restart"')
      .and.contain('data-action="skip"');
  });
});
