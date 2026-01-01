import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import { History, OperationView } from '../detail';
import { Listed, matches, needsYou } from '../listed';
import { lost, Unread } from '../state';
import type { Operation } from '../types';
import { markup, text } from '../../../utils/_test/render';

import { operation } from './operation';

const held = (may: Operation['may'], name = 'held-1') =>
  operation({
    metadata: { name, namespace: 'payments', creationTimestamp: '2026-12-23T10:00:00Z' },
    status: { phase: 'Suspended', approval: { waitingFor: [{ cluster: 'local', step: 'a' }] } },
    may,
  });

const listed = (operations: Operation[], unreadable: string[] = []) =>
  markup(
    React.createElement(Listed, { listed: { operations, unreadable }, showApplication: true, empty: 'Nothing yet' })
  );

describe('a list of Operations', () => {
  it('needs you only for what you may let go on', () => {
    expect(needsYou(held(['approve', 'terminate']))).to.equal(true);
    expect(needsYou(held(['resume']))).to.equal(true);
    expect(needsYou(held(['terminate']))).to.equal(false);
    expect(needsYou(operation({ may: ['terminate'] }))).to.equal(false);
    expect(text(listed([held(['approve'], 'a'), held(['approve'], 'b'), held([], 'c')]))).to.contain(
      '2|need you|2|Waiting for Approval|Show'
    );
    expect(text(listed([held(['approve'])]))).to.contain('1|needs you');
    expect(text(listed([held([])]))).to.not.contain('need');
  });

  it('is filtered by status and environment', () => {
    const op = operation({ status: { phase: 'Failed' } });
    const by = (status: string, env = 'All Environments') => matches(op, status, env);
    expect([by('All Statuses'), by('Failed'), by('Not Finished'), by('Needs You'), by('Succeeded')]).to.deep.equal([
      true,
      true,
      false,
      false,
      false,
    ]);
    expect([by('Failed', 'prod'), by('Failed', 'dev')]).to.deep.equal([true, false]);
    expect(matches(operation(), 'Not Finished', 'prod')).to.equal(true);
  });

  it('names the environments it could not read, and still shows the rest', () => {
    const html = text(listed([operation()], ['dev', 'uat']));
    expect(html).to.contain("Couldn't read the Operations in| dev, uat.".replace('| ', '|')).and.contain('rotate-1');
    expect(text(listed([]))).to.contain('Nothing yet');
  });

  it('says where each is, or that it cannot', () => {
    expect(text(listed([operation()]))).to.contain('rotate|rotate-1|payments|db|Component|prod|local|Running');
    const lost = operation({ sharedNamespace: true, appName: undefined, spec: { target: undefined } });
    expect(text(listed([lost]))).to.contain('rotate|rotate-1|-|No target|-|local|Running');
    expect(listed([lost])).to.contain('href="/operations/prod/rotate-1"');
  });
});

const view = (op: Operation) =>
  React.createElement(OperationView, {
    op,
    appName: 'payments',
    acts: { ask: async () => true },
    onRestart: () => undefined,
    onDue: () => undefined,
  });

describe('the page of an Operation', () => {
  it('shows a card for each cluster, before it starts too', () => {
    const op = operation({ spec: { clusters: ['eu', 'us'] }, status: { phase: 'Pending', workflows: undefined } });
    const page = text(markup(view(op)));
    expect(page).to.contain('eu|Not Started|List|Graph').and.contain('us|Not Started|List|Graph');
    expect(page).to.contain('Created|').and.contain('Parameters|None');
  });

  it('links to the Operation it is part of', () => {
    const metadata = operation().metadata;
    const ownerReferences = [{ kind: 'Operation', name: 'backup-1', controller: true }];
    expect(text(markup(view(operation())))).not.to.contain('Part Of');
    const part = markup(view(operation({ metadata: { ...metadata, ownerReferences } })));
    expect(text(part)).to.contain('Part Of|backup-1');
    expect(part).to.contain('href="/applications/payments/operations/prod/backup-1"');
  });

  it('tells who did what, the latest first', () => {
    const op = operation({
      template: [{ name: 'a', type: 'x', meta: { alias: 'Dump it' } }],
      steps: [{ name: 'a', type: 'x', phase: 'succeeded' }],
      status: {
        droppedAttempts: 3,
        attempts: [
          { action: 'approve', by: 'oisin' },
          { action: 'restart', by: 'niamh', step: 'a', only: true, refreshInputs: true, cluster: 'eu' },
          { action: 'resume', by: 'niamh', refused: 'it is not suspended' },
        ],
      },
    });
    expect(text(markup(React.createElement(History, { op }))).replace(/\|\d[^|]*:\d\d/g, '')).to.equal(
      '-|niamh|asked to resume it|Refused|: it is not suspended|-|niamh|restarted it|just Dump it, with its sources read again, in eu' +
        '|-|oisin|approved it|niamh|started it|3|earlier not kept'
    );
  });

  it('says the same of one that is gone and one not allowed, and why any other read failed', () => {
    const failed = (failure: any) => text(markup(React.createElement(Unread, { failure, onRetry: () => undefined })));
    expect(failed({ code: 33001, message: 'x' })).to.contain('There is no such Operation, or you may not see it');
    expect(failed({ code: 403, message: '403 Forbidden' })).to.equal(
      "You don't have access to this. Ask an admin of the project."
    );
    expect([33001, 403, 500, undefined].map((code) => lost({ code }))).to.deep.equal([true, true, false, false]);
    expect(failed({ code: 500, message: 'etcd is down' })).to.contain('etcd is down|Try Again');
    expect(failed({})).to.contain("VelaUX couldn't be reached.|Try Again");
  });
});

it('the history of an Operation names the people who acted in a role', () => {
  const role = 'system:serviceaccount:vela-system:vela-role-clusters-full';
  const op = operation({
    spec: { invoker: { user: role, person: 'sam' } },
    status: { attempts: [{ action: 'restart', by: role, person: 'kit', startTime: '2026-12-23T11:00:00Z' }] },
  });
  const said = text(markup(React.createElement(History, { op })));
  expect(said).to.match(/kit in role clusters-full\W+restarted it/);
  expect(said).to.match(/sam in role clusters-full\W+created it/);
  expect(said).not.to.contain('KubeVela');
});
