import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import { markup, text } from '../../../utils/_test/render';
import { AccessStatus, Grants, ruleText } from '../access';
import { Stops } from '../run';
import type { Access } from '../types';

const secrets = { apiGroups: [''], resources: ['secrets'], verbs: ['get', 'patch'] };
const jobs = { apiGroups: ['batch'], resources: ['jobs'], verbs: ['create'] };

const access = (more: Partial<Access> = {}): Access => ({
  account: 'vela-system/db-operator',
  namespace: 'shop',
  application: 'vela-system/operation-access-db-operator',
  rules: [secrets, jobs],
  added: [secrets, jobs],
  mayGrant: true,
  yaml: 'kind: Application',
  revision: 'a',
  ...more,
});

const status = (more: Partial<Access>, still = false) =>
  text(markup(React.createElement(AccessStatus, { access: access(more), still, onSetUp: () => undefined })));
const grants = (more: Partial<Access> = {}) => text(markup(React.createElement(Grants, { access: access(more) })));

describe('Setting up access', () => {
  it('says each rule in words', () => {
    expect(ruleText(secrets)).to.equal('get, patch secrets');
    expect(ruleText({ ...jobs, resourceNames: ['a', 'b'] })).to.equal('create jobs.batch named a, b');
    expect(ruleText({ apiGroups: ['', 'apps'], resources: ['x'], verbs: ['get'] })).to.equal('get x, x.apps');
  });

  it('tells who gets what and where, and that who may run it stays the same', () => {
    expect(grants())
      .to.contain('Account|vela-system/db-operator|Namespace|shop')
      .and.contain('get, patch secrets|create jobs.batch')
      .and.contain("Who may run this Operation doesn't change.")
      .and.not.contain('It already has access in')
      .and.not.contain('other Operations need');
  });

  it('tells which rules are new to the other namespaces, and which are there for other Operations', () => {
    const more = grants({ alsoIn: ['bank', 'till'], added: [jobs] });
    expect(more).to.contain('It already has access in|bank, till.').and.contain('count there too:|create jobs.batch');
    expect(more).to.contain('other Operations need');
    expect(grants({ alsoIn: ['bank'], added: [] })).not.to.contain('count there too');
  });

  it('is a button only for somebody who may, and the YAML with why not for everybody else', () => {
    expect(status({})).to.equal('Set Up Access');
    const why = 'You may not change Applications in vela-system';
    const handed = status({ mayGrant: false, why });
    expect(handed).to.contain(`${why}.|Give this to a hub admin:`).and.contain('Copy|kind: Application');
    expect(handed).not.to.contain('Set Up Access');
  });

  it('says how far it has got once granted', () => {
    expect(status({ state: 'Applying' })).to.contain('KubeVela is setting up the access.');
    expect(status({ state: 'Ready' })).to.contain('Checking again.');
    expect(status({ state: 'Ready' }, true)).to.contain("still can't do this");
    expect(status({ state: 'Failed', message: 'no such namespace' })).to.contain('No such namespace');
    expect(status({ state: 'Failed' })).not.to.contain('Set Up Access');
  });

  it('is not offered where the template has no account of its own', () => {
    const check = { refused: 'x', lacks: { access: ['patch secrets'] } };
    const stops = text(markup(React.createElement(Stops, { check, incomplete: false })));
    expect(stops).to.contain('patch secrets').and.not.contain('Set Up Access');
  });
});
