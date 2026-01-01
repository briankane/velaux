import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import type { ComponentLeaving, LeavingComponent } from '@velaux/data';

import { markup, text } from '../../../utils/_test/render';
import { Leavers, Leaving } from '../../ApplicationStatus/leaving';
import { OperationView } from '../detail';
import { operation } from './operation';

const db = (rest: Partial<LeavingComponent> = {}): LeavingComponent => ({
  component: 'db',
  type: 'postgres',
  cluster: 'eu-west',
  template: 'last-backup',
  step: 'Remove the database',
  ...rest,
});
const web: LeavingComponent = { component: 'web', type: 'webservice', cluster: 'eu-west' };
const said = (components: LeavingComponent[], recycling?: boolean) =>
  text(markup(React.createElement(Leavers, { components, recycling })));

describe('what a deployment takes down', () => {
  it('names each component once, with the clusters it leaves and what runs first', () => {
    expect(said([db(), db({ cluster: 'us-east' }), web]))
      .to.contain('This Takes Down')
      .and.contain('db|leaves|eu-west, us-east|once|last-backup|reaches|Remove the database')
      .and.contain('web|leaves|eu-west')
      .and.contain('keeps running where it is');
  });

  it('says nothing of an Operation where none runs, and nothing at all where nothing goes', () => {
    expect(said([web])).to.equal('This Takes Down|web|leaves|eu-west');
    expect(said([])).to.equal('');
  });

  it('says why a component waits where KubeVela can tell no template to run', () => {
    expect(said([db({ template: undefined, step: undefined, refused: 'two templates' })])).to.contain(
      'db|waits in|eu-west: two templates'
    );
  });

  it('names only what waits when all of the application goes', () => {
    expect(said([db({ namespace: 'shop' }), web], true))
      .to.contain('db|leaves|eu-west/shop|once|last-backup')
      .and.contain('Everything else goes at once.')
      .and.not.contain('web');
    expect(said([web], true)).to.equal('');
  });
});

describe('a component that is leaving a cluster', () => {
  const leaving = (rest: Partial<ComponentLeaving> = {}): ComponentLeaving => ({
    component: 'db',
    type: 'postgres',
    cluster: 'eu-west',
    operation: 'remove-db-1',
    state: 'Failed',
    message: 'the last backup failed',
    ...rest,
  });
  const page = (...all: ComponentLeaving[]) =>
    markup(
      React.createElement(Leaving, { appName: 'payments', env: 'prod', leaving: all, onChanged: () => undefined })
    );

  it('says that its Operation failed, that it is still up, and leads there', () => {
    const html = page(leaving());
    expect(text(html))
      .to.contain('db|is leaving|eu-west|, and its Operation failed|postgres')
      .and.contain('It is still up there.')
      .and.not.contain('last backup failed');
    expect(html).to.contain('href="/applications/payments/operations/prod/remove-db-1"');
  });

  it('says what it waits for, in each cluster by itself', () => {
    const words = text(page(leaving({ state: 'Waiting' }), leaving({ cluster: 'us-east' })));
    expect(words)
      .to.contain('db|is leaving|eu-west|postgres')
      .and.contain('until its Operation lets it go')
      .and.contain('db|is leaving|us-east|, and its Operation failed');
  });

  it('names the namespace only where it leaves more than one of a cluster', () => {
    expect(text(page(leaving({ namespace: 'shop' })))).to.contain('is leaving|eu-west|,');
    expect(text(page(leaving({ namespace: 'shop' }), leaving({ namespace: 'till' }))))
      .to.contain('eu-west/shop')
      .and.contain('eu-west/till');
  });

  it('names the part that leaves, where the rest of its component stays', () => {
    const words = text(page(leaving({ part: 'db/store' }), leaving({ part: 'db/cache', state: 'Waiting' })));
    expect(words).to.contain('db/store|is leaving|eu-west|, and').and.contain('db/cache|is leaving|eu-west|postgres');
  });

  it('has no Operation to open where none could be started', () => {
    expect(text(page(leaving({ state: 'Refused', operation: undefined, message: 'two templates' }))))
      .to.contain('could not be started.|Two templates.')
      .and.not.contain('Open Operation');
    expect(page()).to.equal('');
  });

  it('is still up on the page of its Operation, which says why it runs', () => {
    const op = operation({
      template: [{ name: 'remove', type: 'remove-target' }],
      steps: [{ name: 'remove', type: 'remove-target', phase: 'pending' }],
      status: { phase: 'Failed', message: 'the last backup failed' },
      may: ['restart', 'skip'],
    });
    op.spec = {
      ...op.spec,
      clusters: ['eu-west'],
      target: { kind: 'Component', application: 'payments', name: 'db' },
      removal: { uid: 'u' },
    };
    const none = () => undefined;
    const view = React.createElement(OperationView, {
      op,
      acts: { ask: async () => true },
      onRestart: none,
      onSkip: none,
      onDue: none,
    });
    expect(text(markup(view)))
      .to.contain('has not been removed')
      .and.contain('It is still up there.')
      .and.contain('because the component left eu-west')
      .and.not.contain('Removed By');
    op.spec.removal = { uid: 'u', removedBy: { user: 'ann' }, component: { part: 'db/store' } };
    expect(text(markup(view)))
      .to.contain('db/store|has not been removed')
      .and.contain('because db/store left eu-west')
      .and.contain('Removed By|ann');
  });
});
