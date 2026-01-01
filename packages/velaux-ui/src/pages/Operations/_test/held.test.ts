import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import { markup, text } from '../../../utils/_test/render';
import type { Acts } from '../actions';
import { HeaderActions } from '../actions';
import { holding, whyNotApprove } from '../held';
import { Skipping } from '../skip';
import type { Operation, OperationAction, OperationPhase, Point } from '../types';
import { operation } from './operation';

const never = { ask: async () => true };
const none = () => undefined;
const card = (op: Operation, acts: Acts = never) => {
  const Held = holding(op);
  return Held ? markup(React.createElement(Held, { op, acts, onRestart: none, onSkip: none, onDue: none })) : '';
};
const header = (op: Operation, acts: Acts = never) =>
  text(markup(React.createElement(HeaderActions, { op, acts, onRestart: none })));

const template = [
  { name: 'copy', type: 'x', meta: { alias: 'Copy it' } },
  { name: 'switch', type: 'x', meta: { alias: 'Switch over', impact: 'Irreversible' as const } },
];
const copied = [{ name: 'copy', type: 'x', phase: 'succeeded' }];
const all: OperationAction[] = ['approve', 'restart', 'resume', 'suspend', 'terminate'];
const held = (status: Partial<Operation['status']>, rest: Partial<Operation> = {}, steps = copied) =>
  operation({ template, steps, may: all, ...rest, status: { phase: 'Suspended', ...status } } as any);
const soon = new Date(Date.now() + 2.5 * 3600 * 1000).toISOString();
const waiting = {
  waitingFor: [{ cluster: 'local', step: 'switch' }],
  needed: 2,
  approvals: [{ by: 'conor', time: soon }],
};

describe('what an Operation needs from somebody', () => {
  it('is nothing while a step runs', () => {
    expect(card(held({ phase: 'Running', starting: [{ cluster: 'local', step: 'switch' }] }))).to.equal('');
  });

  const cases: Array<[string, Operation, string[], string[]]> = [
    [
      'an approval, with who has given one',
      held({ approval: waiting }),
      ['Waiting for Approval|: Switch over', "This step can't be undone.", 'approvals', 'conor', 'Needed'],
      ['approve', 'terminate'],
    ],
    ['a delayed start', held({ startsAt: soon }, {}, []), ['Starts in|2', 'Cancel|Start Now'], ['terminate', 'resume']],
    ['a start', held({}, {}, []), ['Ready to Start', 'Start|Cancel'], ['resume', 'terminate']],
    [
      'a look at a step that was cut off',
      held({ starting: [{ cluster: 'local', step: 'switch' }], approval: waiting }),
      ['Needs Checking|: Switch over', 'Run the Step Again|Terminate'],
      ['resume', 'terminate'],
    ],
    ['resuming', held({ message: 'suspended by conor' }), ['Suspended', 'Suspended by conor'], ['resume', 'terminate']],
    ['a restart', held({ phase: 'Failed', message: 'no room' }), ['Failed|No room|Restart'], ['restart']],
  ];
  it('points to the Operation that started it, where only that can run it again', () => {
    const ownerReferences = [{ kind: 'Operation', name: 'backup-1', controller: true }];
    const metadata = { name: 'part-1', namespace: 'payments', creationTimestamp: '', ownerReferences };
    const part = held({ phase: 'Failed', message: 'no room' }, { metadata, may: [] });
    expect(text(card(part))).to.contain('To run it again, restart|backup-1');
    expect(card(part)).to.contain('href="/applications/payments/operations/prod/backup-1"');
    expect(text(card({ ...part, may: ['restart'] }))).not.to.contain('To run it again');
    expect(text(card(held({ phase: 'Failed' }, { may: [] })))).not.to.contain('To run it again');
  });

  cases.forEach(([name, op, says, buttons]) =>
    it(`is ${name}`, () => {
      const html = card(op);
      says.forEach((s) => expect(text(html)).to.contain(s));
      expect(Array.from(html.matchAll(/data-action="(\w+)"/g)).map((m) => m[1])).to.deep.equal(buttons);
      expect(Array.from(card({ ...op, may: [] }).matchAll(/data-action/g))).to.have.length(0);
    })
  );

  it('is nothing while it runs, or once it is over and fine', () => {
    (['Running', 'Succeeded', 'Cancelled'] as const).forEach((phase) => expect(card(held({ phase }))).to.equal(''));
  });

  it('is nothing of an approval once the run is over', () => {
    expect(card(held({ phase: 'Cancelled', approval: waiting }))).to.equal('');
  });

  it('links to the Operation it is behind', () => {
    const op = held({ phase: 'Pending', waitsFor: { operation: 'dump-1', cluster: 'eu' } }, {}, []);
    expect(card(op)).to.contain('href="/applications/payments/operations/prod/dump-1"');
    expect(text(card(op)))
      .to.contain('Waiting for Another Operation')
      .and.contain('has the same target in|eu')
      .and.contain('Cancel');
    const other = held({ phase: 'Pending', message: 'the target is gone' }, {}, []);
    expect(text(card(other))).to.equal('Not Started|The target is gone|Cancel');
  });

  it('says which type a failed migration still runs as', () => {
    const op = held({ phase: 'Failed', message: 'locked' });
    op.spec.migration = { from: 'aws/bucket', to: 'gcp/bucket', revision: 'v2' };
    expect(text(card(op)))
      .to.contain('db|was not migrated in|local')
      .and.contain('aws/bucket');
    expect(card(op)).to.contain('href="/applications/payments/revisions"');
    const left = card({ ...op, dropped: true, may: [] });
    expect(text(left)).to.contain('nothing waits for this').and.not.contain('still runs as');
    expect(left).not.to.contain('/revisions');
  });
});

describe('an Operation that a cluster of a pool waits for', () => {
  const of = (when: Point, phase: OperationPhase, rest: Partial<Operation> = {}, status = {}) =>
    held({ phase, message: 'no answer', ...status }, {
      may: ['restart', 'skip'],
      ...rest,
      spec: { pool: { name: 'web', cluster: 'web-1', when } },
    } as any);
  it('says what waits, whether it failed or was ended', () => {
    const says: Record<Point, string> = {
      join: 'web-1 waits for this before applications are placed on it',
      beforeUpdate: 'web-1 waits for this before it is updated',
      afterUpdate: 'The pool waits for this after updating web-1',
      beforeRemove: 'web-1 waits for this before it is removed',
    };
    (Object.keys(says) as Point[]).forEach((when) =>
      (['Failed', 'Cancelled'] as const).forEach((phase) => expect(text(card(of(when, phase)))).to.contain(says[when]))
    );
  });
  it('says so where nothing waits any more', () => {
    const left = text(card(of('beforeRemove', 'Failed', { dropped: true, may: [] })));
    expect(left).to.contain('web-1 no longer waits for this.').and.not.contain('before it is removed');
    expect(card(of('beforeRemove', 'Cancelled', { dropped: true }))).to.equal('');
  });
  it('was skipped by somebody', () => {
    const skipped = of('beforeRemove', 'Cancelled', {}, { skipped: { by: 'aoife', time: soon } });
    expect(text(card(skipped))).to.contain('web-1|went on without this Operation.');
  });
  it('says what skipping it comes to', () => {
    const asks = (when: Point) =>
      text(markup(React.createElement(Skipping, { op: of(when, 'Failed'), sure: false, onSure: none })));
    expect(asks('beforeRemove')).to.contain('web-1 no longer waits for this before it is removed');
    expect(asks('beforeRemove')).to.contain('Continue Without Them').and.contain('left for you to do');
    expect(asks('afterUpdate')).to.contain('The pool no longer waits for this after updating web-1');
  });
});

describe('why somebody may not approve', () => {
  const refused = (status: any, spec: any = {}, you = 'oisin') =>
    whyNotApprove(
      operation({ approvalRefused: 'as KubeVela says', you, spec, status: { approval: { ...waiting, ...status } } })
    );
  it('is in words to them where it is about them', () => {
    expect(refused({}, {}, 'niamh')).to.contain('You started this');
    expect(
      refused({}, { invoker: { user: 'system:serviceaccount:payments:vela-role-on-call', person: 'oisin' } })
    ).to.contain('You started this');
    expect(refused({}, {}, 'conor')).to.contain('You have approved this');
    expect(refused({ restartedBy: 'oisin' })).to.contain('You restarted this');
    expect(refused({}, { migration: { from: 'a', to: 'b', revision: 'r', changedBy: 'oisin' } })).to.contain(
      'You changed the type'
    );
    expect(
      refused({}, { migration: { part: 'web/store', from: 'a', to: 'b', revision: 'r', changedBy: 'oisin' } })
    ).to.contain('You last changed the component');
    const role = { user: 'system:serviceaccount:access:vela-role-on-call', person: 'oisin' };
    [{ user: 'oisin' }, role].forEach((by) => {
      expect(refused({}, { removal: { uid: 'u', removedBy: by } })).to.contain('You removed this');
      expect(refused({}, { upgrade: { uid: 'u', from: '1', to: '2', changedBy: by } })).to.contain('You moved this');
    });
  });
  it("is KubeVela's word otherwise, and nothing where they may", () => {
    expect(refused({})).to.equal('as KubeVela says');
    expect(refused({}, { removal: { uid: 'u' } })).to.equal('as KubeVela says');
    expect(refused({}, { removal: { uid: 'u', removedBy: { user: 'niamh' } } })).to.equal('as KubeVela says');
    expect(whyNotApprove(operation())).to.equal(undefined);
  });
});

describe('a migration that failed', () => {
  const failed = (part?: string) =>
    card(
      operation({
        appName: 'shop',
        may: ['restart', 'skip'],
        spec: { target: { kind: 'Component', name: 'web' }, migration: { part, from: 'a', to: 'b', revision: 'r' } },
        status: { phase: 'Failed', message: 'no room' },
      } as any)
    );
  it('goes back through the revisions of the application', () => {
    expect(text(failed())).to.contain('web').and.to.contain('Go Back to the Old Type');
  });
  it('names a part, which no revision puts back', () => {
    expect(text(failed('web/store')))
      .to.contain('web/store')
      .and.not.to.contain('Go Back to the Old Type');
  });
});

describe('the buttons of a run nobody is waited for', () => {
  it('are those it may be asked to do', () => {
    const op = (phase: any, may: OperationAction[]) => operation({ may, status: { phase } });
    expect(header(op('Running', ['suspend', 'terminate']))).to.equal('Suspend|Terminate');
    expect(header(op('Running', ['resume', 'terminate']))).to.equal('Resume|Terminate');
    expect(header(op('Succeeded', ['restart']))).to.equal('Restart');
    expect(header(op('Running', []))).to.equal('');
  });

  it('keep showing what was asked until KubeVela has done it, and leave the rest be', () => {
    const op = operation({
      may: ['terminate'],
      status: { phase: 'Running', request: { action: 'suspend', by: 'niamh' } },
    });
    const html = markup(
      React.createElement(HeaderActions, { op, acts: { ...never, asked: op.status.request?.action }, onRestart: none })
    );
    expect(text(html)).to.equal('Suspend|Terminate');
    expect(html).to.match(/data-action="suspend"[^>]*next-btn-loading/);
    expect(html).not.to.match(/disabled/);
    expect(
      markup(
        React.createElement(HeaderActions, { op, acts: { ...never, asked: 'suspend', sending: true }, onRestart: none })
      )
    ).to.match(/disabled/);
  });
});
