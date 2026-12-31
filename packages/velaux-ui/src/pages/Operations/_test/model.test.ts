import { expect } from 'chai';
import moment from 'moment';

import {
  ago,
  duration,
  going,
  operationLink,
  asker,
  person,
  state,
  templateOf,
  took,
  when,
  workflowState,
  worstImpact,
} from '../model';
import { operation } from './operation';

describe('an Operation', () => {
  it('reads as its phase, or as what holds it', () => {
    const ran = [{ cluster: 'local', status: 'suspending', steps: [{ name: 'a', type: 'x', phase: 'succeeded' }] }];
    const at = (status: any) => state(operation({ status })).label;
    expect(at({ phase: 'Running' })).to.equal('Running');
    expect(at({ phase: undefined })).to.equal('Pending');
    expect(at({ phase: 'Suspended' })).to.equal('Ready to Start');
    expect(at({ phase: 'Suspended', workflows: ran })).to.equal('Suspended');
    expect(at({ phase: 'Suspended', startsAt: '2026-12-23T10:00:30Z' })).to.equal('Starting Soon');
    expect(at({ phase: 'Suspended', approval: { waitingFor: [{ cluster: 'local', step: 'a' }] } })).to.equal(
      'Waiting for Approval'
    );
    expect(at({ phase: 'Suspended', approval: { waitingFor: [] }, workflows: ran })).to.equal('Suspended');
    expect(at({ phase: 'Suspended', starting: [{ cluster: 'local', step: 'a' }] })).to.equal('Needs Checking');
  });

  it('may still change until it is over and nothing is asked of it', () => {
    expect(going(operation())).to.equal(true);
    expect(going(operation({ status: { phase: 'Failed' } }))).to.equal(false);
    expect(going(operation({ status: { phase: 'Failed', request: { action: 'restart', by: 'niamh' } } }))).to.equal(
      true
    );
  });

  it('stands on its own in each cluster', () => {
    const op = operation({ status: { phase: 'Suspended', approval: { waitingFor: [{ cluster: 'eu', step: 'a' }] } } });
    const at = (status: string) => workflowState(op, { cluster: 'eu', status, steps: [] }).label;
    expect(['succeeded', 'failed', 'terminated', 'suspending'].map(at)).to.deep.equal([
      'Succeeded',
      'Failed',
      'Cancelled',
      'Waiting for Approval',
    ]);
    op.status.phase = 'Running';
    expect(['suspending', 'executing', ''].map(at)).to.deep.equal(['Suspended', 'Running', 'Not Started']);
  });

  it('is under its application where it has one', () => {
    expect(operationLink({ appName: 'payments', env: 'prod' }, 'op')).to.equal(
      '/applications/payments/operations/prod/op'
    );
    expect(operationLink({ env: 'prod' }, 'op')).to.equal('/operations/prod/op');
  });
});

describe('templateOf', () => {
  const template = [
    { name: 'save', type: 'x', forEach: {} },
    {
      name: 'save-all',
      type: 'step-group',
      forEach: {},
      subSteps: [
        { name: 'it', type: 'one' },
        { name: 'do-it', type: 'two' },
      ],
    },
    { name: 'group', type: 'step-group', subSteps: [{ name: 'inner', type: 'three' }] },
  ];
  const op = operation({
    template,
    steps: [{ name: 'save', type: 'x', phase: 'running', subSteps: [{ name: 'save-all-it', type: 'x' }] }],
  });
  const of = (name: string) => templateOf(op, op.status.workflows![0], name);

  it('is the step, or what the pass repeats', () => {
    expect(of('save')).to.equal(template[0]);
    expect(of('inner')).to.equal(template[2].subSteps![0]);
    expect(of('save-3')).to.equal(template[0]);
    expect(of('save-all-3-do-it')).to.equal(template[1].subSteps![1]);
    expect(of('gone')).to.equal(undefined);
  });

  it('believes the loop that ran the pass over its name', () => {
    expect(of('save-all-it')).to.equal(template[0], "save's item is called all-it");
  });
});

describe('times', () => {
  const now = Date.parse('2026-12-23T14:00:00Z');
  it('are in their two largest units', () => {
    expect([0, 24, 200, 3600, 7500, 100000].map((s) => duration(s * 1000))).to.deep.equal([
      '0s',
      '24s',
      '3m 20s',
      '1h',
      '2h 5m',
      '1d 3h',
    ]);
    expect(ago('2026-12-23T11:30:00Z', now)).to.equal('2h ago');
    expect(took('2026-12-23T13:59:00Z', undefined, now)).to.equal('1m');
    expect(took(undefined)).to.equal('-');
  });

  it("are the reader's own, dated where not today", () => {
    const at = moment(now).subtract(3, 'days');
    expect(when(moment(now).toISOString(), now)).to.equal(moment(now).format('HH:mm'));
    expect(when(at.toISOString(), now)).to.equal(at.format('D MMM HH:mm'));
    expect(when(undefined)).to.equal('-');
  });
});

it('worstImpact is the strongest, Safe where none is named', () => {
  const steps = (...impacts: any[]) => impacts.map((impact) => ({ name: 'a', type: 'x', meta: { impact } }));
  expect(worstImpact(steps(undefined))).to.equal('Safe');
  expect(worstImpact(steps('Disruptive', 'Irreversible', 'Safe'))).to.equal('Irreversible');
});

it("person reads KubeVela's own account as KubeVela", () => {
  expect(person('system:serviceaccount:vela-system:kubevela-vela-core')).to.equal('KubeVela');
  expect(person('niamh')).to.equal('niamh');
  expect(person(undefined)).to.equal('-');
});

it('asker names whoever is behind a role, and never takes a role for KubeVela', () => {
  const role = 'system:serviceaccount:vela-system:vela-role-clusters-full';
  expect(asker({ user: role, person: 'sam' })).to.equal('sam in role clusters-full');
  expect(asker({ user: role })).to.equal('role clusters-full');
  expect(asker({ user: 'system:serviceaccount:acme-api:vela-role-on-call', person: 'sam' })).to.equal('sam in role on-call');
  expect(asker({ user: 'system:serviceaccount:vela-system:kubevela-vela-core' })).to.equal('KubeVela');
  expect(asker({ user: 'niamh' })).to.equal('niamh');
  expect(asker(undefined)).to.equal('-');
});
