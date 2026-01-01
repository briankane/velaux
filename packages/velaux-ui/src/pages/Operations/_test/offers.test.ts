import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import { markup, text } from '../../../utils/_test/render';
import type { Filled } from '../offers';
import {
  aheadIn,
  approvers,
  choicesOf,
  clustersShown,
  clustersWith,
  defaultsOf,
  groupsOf,
  howLong,
  irreversible,
  labelChoices,
  mayRun,
  planOf,
  requestOf,
  ticked,
  toldOf,
  unfilled,
  unsaid,
} from '../offers';
import { Irreversible, OperationsMenu, Picker, Plan, Stops, Waits, waitsOf, Where } from '../run';
import type { Offer, OfferDetail } from '../types';

const offer = (name: string, env = 'prod', more: Partial<Offer> = {}): Offer => ({
  id: `vela-system.${name}`,
  env,
  name,
  impact: 'Safe',
  targets: [{ component: 'db', type: 'postgres' }],
  ...more,
});
const whole = [{}];
const steps = [
  { name: 'pause', type: 'x', alias: 'Pause writes', impact: 'Disruptive' as const },
  {
    name: 'both',
    type: 'step-group',
    steps: [
      { name: 'promote', type: 'x', alias: 'Promote the standby', impact: 'Irreversible' as const },
      { name: 'tell', type: 'x' },
    ],
  },
];
const detail = (more: Partial<OfferDetail> = {}): OfferDetail => ({
  ...offer('failover'),
  steps,
  clusters: [
    { name: 'eu-1', labels: { region: 'eu', tier: 'gold' } },
    { name: 'eu-2', labels: { region: 'eu' } },
    { name: 'us-1', labels: { region: 'us' } },
    { name: 'bare' },
  ],
  ...more,
});
const filled = (more: Partial<Filled> = {}): Filled => ({
  env: 'prod',
  parameters: {},
  keep: "The Hub's Default",
  deleteFailed: false,
  ...more,
});
const read = (element: React.ReactElement) => text(markup(element));

describe('What may be run', () => {
  const offers = [
    offer('rotate'),
    offer('rotate', 'dev'),
    offer('dump', 'dev'),
    offer('failover', 'prod', { targets: whole, description: 'Go to the replica' }),
  ];

  it('is one choice for each Operation and target, with the environments it may be run in', () => {
    expect(choicesOf(offers, 'db').map((c) => [c.name, c.offers.map((o) => o.env)])).to.deep.equal([
      ['dump', ['dev']],
      ['rotate', ['prod', 'dev']],
    ]);
    expect(choicesOf(offers).map((c) => c.name)).to.deep.equal(['failover']);
    expect(choicesOf(offers, 'web')).to.deep.equal([]);
  });

  it('is grouped with the whole application first, and searched by name, description and component', () => {
    expect(groupsOf(offers).map((g) => [g.component, g.type])).to.deep.equal([
      [undefined, undefined],
      ['db', 'postgres'],
    ]);
    const found = (q: string) => groupsOf(offers, q).flatMap((g) => g.choices.map((c) => c.name));
    expect(found('replica')).to.deep.equal(['failover']);
    expect(found('DB')).to.deep.equal(['dump', 'rotate']);
    expect(found('nothing')).to.deep.equal([]);
  });

  it('is no action on a component nothing may be run on', () => {
    const menu = (component: string) =>
      markup(React.createElement(OperationsMenu, { offers, component, onPick: () => {} }));
    expect(menu('web')).to.equal('');
    expect(menu('db')).to.contain('Run Operation');
  });

  it('names the environments that could not be read', () => {
    const listed = { offers, unreadable: ['staging'] };
    expect(read(React.createElement(Picker, { on: 'shop', listed, onPick: () => {} }))).to.contain('staging');
  });
});

describe('What a run waits for', () => {
  it('is as many approvals as the template asks for, or at most what its rules may', () => {
    expect(approvers()).to.equal(undefined);
    expect(approvers({})).to.deep.equal({ people: 1, perhaps: false });
    expect(approvers({ count: 2 })).to.deep.equal({ people: 2, perhaps: false });
    expect(approvers({ rules: [{ when: 'x' }, { when: 'y', count: 3 }] })).to.deep.equal({ people: 3, perhaps: true });
    expect(approvers({ count: 2, rules: [{ when: 'x' }] })).to.deep.equal({ people: 2, perhaps: true });
  });

  it('is said in the list', () => {
    expect(waitsOf(offer('a'))).to.deep.equal([]);
    expect(waitsOf(offer('a', 'prod', { approval: { count: 1 }, startDelay: '1m30s' }))).to.deep.equal([
      'Needs approval by 1 person',
      'Starts after 1m30s',
    ]);
    expect(
      waitsOf(offer('a', 'prod', { approval: { rules: [{ when: 'x', count: 2 }] }, startSuspended: true }))
    ).to.deep.equal(['May need approval by up to 2 people', 'Waits to be started']);
  });

  it('is shown in the plan before the step it holds, a step of a group included', () => {
    const order = (before?: string) => planOf(steps, { before }).map((r) => (r.gate ? 'approval' : r.step.name));
    expect(order('promote')).to.deep.equal(['pause', 'both', 'approval', 'promote', 'tell']);
    expect(order()).to.deep.equal(['approval', 'pause', 'both', 'promote', 'tell']);
    expect(planOf(steps).some((r) => r.gate)).to.equal(false);
    const plan = read(
      React.createElement(Plan, {
        detail: detail({ approval: { count: 2, before: 'promote', expiresAfter: '24h0m0s' } }),
      })
    );
    expect(plan).to.contain('Waits for approval by').and.to.contain('24h').and.not.to.contain('24h0m');
  });

  it('says which steps run at the same time, and what the others wait for', () => {
    const plan = (more: Partial<OfferDetail>) => read(React.createElement(Plan, { detail: detail(more) }));
    const together = 'Steps start together unless they wait for another.';
    const each = { name: 'each', type: 'x', loop: true };
    const waits = { ...each, alias: 'Tell each', dependsOn: ['pause', 'both'] };
    expect(plan({})).not.to.contain(together).and.not.to.contain('at the same time');
    expect(plan({ steps: [waits] })).not.to.contain('after', 'steps in order wait for the one before');
    expect(plan({ parallel: true, steps: [...steps, waits] }))
      .to.contain(together)
      .and.to.contain('Tell each|after|Pause writes, both');
    const group = {
      ...steps[1],
      parallel: true,
      steps: [...(steps[1].steps || []), { ...waits, dependsOn: ['tell'] }],
    };
    expect(plan({ steps: [group] }))
      .to.contain('both|its steps at the same time')
      .and.to.contain('after|tell');
    expect(plan({ steps: [each] })).to.contain('once for each item, one at a time');
    expect(plan({ steps: [{ ...each, parallelPasses: true }] })).to.contain('once for each item, all at once');
  });

  it('shortens a duration without changing it', () => {
    expect(['24h0m0s', '1h30m0s', '30s', '10m0s', '1m30s', '1h0m5s', '20m0s'].map(howLong)).to.deep.equal([
      '24h',
      '1h30m',
      '30s',
      '10m',
      '1m30s',
      '1h0m5s',
      '20m',
    ]);
  });

  it('is another run on the same target, as a link, and whatever else KubeVela warns of', () => {
    const ahead = 'this Operation will wait for dump-1, dump-2, which has the same target';
    const own = 'this Operation will wait before promote until approved by 2 other than niamh';
    expect(aheadIn(ahead)).to.deep.equal(['dump-1', 'dump-2']);
    expect(aheadIn(own)).to.equal(undefined);
    expect(toldOf([ahead, own], { count: 2 })).to.deep.equal([ahead]);
    expect(toldOf([ahead, own])).to.deep.equal([ahead, own], 'one that another Operation it starts waits for');
    const html = markup(
      React.createElement(Waits, {
        on: 'shop',
        env: 'prod',
        offer: offer('a'),
        check: { warnings: [ahead, 'this Operation does not run in us-1'] },
      })
    );
    expect(html).to.contain('/applications/shop/operations/prod/dump-2');
    expect(text(html)).to.contain('It does not run in us-1.');
  });
});

describe('What a run is asked for with', () => {
  const choice = { name: 'rotate', component: 'db' };

  it('leaves out what is left to KubeVela', () => {
    expect(JSON.parse(JSON.stringify(requestOf(choice, filled({ parameters: { a: undefined } }))))).to.deep.equal({
      env: 'prod',
      template: 'rotate',
      component: 'db',
    });
  });

  it('has the parameters, clusters and retention that are picked', () => {
    const asked = filled({ clusters: ['eu-1'], parameters: { keep: 0, note: '' }, keep: 'Always', deleteFailed: true });
    expect(requestOf(choice, asked)).to.deep.equal({
      env: 'prod',
      template: 'rotate',
      component: 'db',
      clusters: ['eu-1'],
      parameters: { keep: 0, note: '' },
      ttlSeconds: 0,
      deleteFailed: true,
    });
  });

  it('opens with the defaults, and knows what is still to be filled in', () => {
    const form: any[] = [
      { jsonKey: 'version', validate: { required: true } },
      { jsonKey: 'keep', validate: { defaultValue: 0 } },
    ];
    expect(defaultsOf(form)).to.deep.equal({ keep: 0 });
    expect(unfilled(form, { keep: 0 })).to.equal(true);
    expect(unfilled(form, { version: '17' })).to.equal(false);
  });
});

describe('Where a run goes', () => {
  const { clusters } = detail();

  it('is where KubeVela would run it, until somebody picks', () => {
    expect(ticked(filled(), clusters)).to.deep.equal(['eu-1', 'eu-2', 'us-1', 'bare']);
    expect(ticked(filled(), clusters, { clusters: ['eu-1', 'new'] })).to.deep.equal(['eu-1', 'new']);
    expect(ticked(filled({ clusters: ['us-1'] }), clusters, { clusters: ['eu-1'] })).to.deep.equal(['us-1']);
    expect(clustersShown(clusters, { clusters: ['eu-1', 'new'] }).map((c) => c.name)).to.deep.equal([
      'eu-1',
      'eu-2',
      'us-1',
      'bare',
      'new',
    ]);
  });

  it('is never everywhere because nothing is ticked', () => {
    expect(mayRun(filled({ clusters: [] }))).to.equal(false);
    expect(mayRun(filled())).to.equal(true);
  });

  it('is chosen by the labels KubeVela shows, and only for a label a cluster has', () => {
    expect(labelChoices(clusters)).to.deep.equal(['region=eu', 'region=us', 'tier=gold']);
    expect(clustersWith(clusters, ['region=eu'])).to.deep.equal(['eu-1', 'eu-2']);
    expect(clustersWith(clusters, ['region=eu', 'region=us'])).to.deep.equal(['eu-1', 'eu-2', 'us-1']);
    expect(clustersWith(clusters, ['region=eu', 'tier=gold'])).to.deep.equal(['eu-1']);
  });

  it('offers no labels where none are shown, and names still', () => {
    const where = (d: OfferDetail) =>
      read(
        React.createElement(Where, {
          choice: { ...choicesOf([d], 'db')[0] },
          detail: d,
          filled: filled(),
          onChange: () => {},
        })
      );
    expect(where(detail())).to.contain('Pick by Label');
    const bare = where(detail({ clusters: [{ name: 'eu-1' }, { name: 'us-1', alias: 'Ohio' }] }));
    expect(bare).not.to.contain('Pick by Label');
    expect(bare).to.contain('eu-1').and.to.contain('Ohio');
    expect(bare).not.to.contain('Disconnected');
    expect(where(detail({ clusters: [{ name: 'eu-1', disconnected: true }] }))).to.contain('eu-1|Disconnected');
    const once = where(detail({ runOnce: true, clusters: [] }));
    expect(once).to.contain('Runs once, on the hub');
  });
});

describe('What stops a run', () => {
  const stops = (check: any, incomplete = false) => read(React.createElement(Stops, { check, incomplete }));

  it('is what KubeVela says, but not of parameters still to be filled in', () => {
    const missing = { refused: 'version is missing', onlyParameters: true };
    expect(stops(missing, true)).to.equal('');
    expect(stops(missing)).to.equal('Version is missing');
    expect(stops({ refused: 'niamh may not operate' }, true)).to.equal('Niamh may not operate');
    expect(stops({})).to.equal('');
    expect(mayRun(filled(), missing)).to.equal(true);
    expect(mayRun(filled(), { refused: 'no' })).to.equal(false);
  });

  it('is said once where running it was refused for the same', () => {
    const failure = { code: 400, message: 'keep is out of bound' };
    expect(unsaid(failure, { refused: 'keep is out of bound' })).to.equal(undefined);
    expect(unsaid(failure, { refused: 'something else' })).to.equal(failure);
    expect(unsaid(failure)).to.equal(failure);
    expect(unsaid(undefined, {})).to.equal(undefined);
  });

  it('lists what its account may not do', () => {
    const lacks = {
      runsAs: 'system:serviceaccount:vela-system:db-operator',
      namespace: 'shop',
      access: ['patch secrets'],
    };
    expect(stops({ refused: 'x', lacks }))
      .to.contain('vela-system/db-operator')
      .and.to.contain('patch secrets');
    const unnamed = stops({ refused: 'x', lacks: { access: ['patch secrets'] } });
    expect(unnamed).to.contain('The account it runs as may not do this:|patch secrets');
  });

  it('warns of the steps that can not be undone', () => {
    expect(irreversible(steps).map((s) => s.name)).to.deep.equal(['promote']);
    const warned = (more: Partial<OfferDetail>) =>
      read(React.createElement(Irreversible, { detail: detail({ impact: 'Irreversible', ...more }) }));
    expect(warned({ approval: { before: 'promote' } }))
      .to.contain('Promote the standby')
      .and.to.contain('once approved');
    expect(warned({ approval: { before: 'promote', rules: [{ when: 'x' }] } })).not.to.contain('once approved');
    expect(warned({ approval: { before: 'tell' } })).not.to.contain('once approved');
    expect(read(React.createElement(Irreversible, { detail: detail() }))).to.equal('');
  });
});
