import { expect } from 'chai';
import type { ApplicationTrigger } from '@velaux/data';

import { actionSummary, fromForm, sourceSummary, toForm } from '../appTrigger';

const rotate: ApplicationTrigger = {
  name: 'on-rotate',
  source: {
    type: 'resource-watcher',
    properties: { apiVersion: 'v1', kind: 'Secret', name: 'db-creds', events: ['update'], matchingLabels: { a: 'b' } },
  },
  filter: 'context.changed.data != _|_',
  action: { type: 'restart-workflow' },
  cooldown: '1m',
};

describe('toForm and fromForm', () => {
  it('give back the trigger they were given', () => {
    expect(fromForm(toForm(rotate), rotate)).to.deep.equal(rotate);
  });
  it('keep properties the form does not edit while the source type stays', () => {
    const form = { ...toForm(rotate), 'resource-watcher.name': 'other' };
    expect(fromForm(form, rotate).source.properties).to.deep.equal({
      apiVersion: 'v1',
      kind: 'Secret',
      name: 'other',
      events: ['update'],
      matchingLabels: { a: 'b' },
    });
  });
  it('start a new source type afresh', () => {
    const form = { ...toForm(rotate), sourceType: 'cronjob', 'cronjob.schedule': '0 2 * * *' };
    expect(fromForm(form, rotate).source).to.deep.equal({ type: 'cronjob', properties: { schedule: '0 2 * * *' } });
  });
  it('drop a step or version the action does not take', () => {
    const t = fromForm({ ...toForm(), name: 'x', step: 'approve', version: 'v2' });
    expect(t.action).to.deep.equal({ type: 'restart-workflow' });
    const r = fromForm({ ...toForm(), name: 'x', actionType: 'resume', step: 'approve' });
    expect(r.action).to.deep.equal({ type: 'resume', properties: { step: 'approve' } });
    const u = fromForm({
      ...toForm(),
      name: 'x',
      actionType: 'update-revision',
      version: '$(context.data.data.release)',
    });
    expect(u.action.properties?.version).to.equal('$(context.data.data.release)');
  });
  it('name the component to restart, and only for that action', () => {
    const t = fromForm({ ...toForm(), name: 'x', actionType: 'restart-component', component: 'page' });
    expect(t.action).to.deep.equal({ type: 'restart-component', properties: { component: 'page' } });
    expect(fromForm(toForm(t), t)).to.deep.equal(t);
    expect(actionSummary(t)).to.equal('restart-component page');
    expect(fromForm({ ...toForm(t), actionType: 'terminate' }, t).action).to.deep.equal({ type: 'terminate' });
    expect(fromForm({ ...toForm(t), component: '' }, t).action).to.deep.equal({ type: 'restart-component' });
  });
  it('leave out empty fields and an unset suspend', () => {
    const t = fromForm({ ...toForm(), name: 'x', filter: '', 'resource-watcher.events': [], suspend: false });
    expect(t).to.deep.equal({ name: 'x', source: { type: 'resource-watcher' }, action: { type: 'restart-workflow' } });
  });
});

describe('summaries', () => {
  it('say what fires a trigger', () => {
    expect(sourceSummary(rotate)).to.equal('Secret db-creds (update)');
    expect(sourceSummary({ ...rotate, source: { type: 'cronjob', properties: { schedule: '0 2 * * *' } } })).to.equal(
      '0 2 * * *'
    );
    expect(sourceSummary({ ...rotate, source: { type: 'app-event', properties: { events: ['deployed'] } } })).to.equal(
      'deployed'
    );
    expect(
      sourceSummary({
        ...rotate,
        source: { type: 'oci', properties: { registry: 'hub', repository: 'api', tag: 'latest' } },
      })
    ).to.equal('hub/api:latest');
  });
  it('say what a trigger does', () => {
    expect(actionSummary(rotate)).to.equal('restart-workflow');
    expect(actionSummary({ ...rotate, action: { type: 'resume', properties: { step: 'approve' } } })).to.equal(
      'resume approve'
    );
    expect(actionSummary({ ...rotate, action: { type: 'update-revision', properties: { version: 'v2' } } })).to.equal(
      'update-revision to v2'
    );
  });
});
