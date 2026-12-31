import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import type { Removal, TenantSettings } from '../../../api/tenantSettings';
import { markup, text } from '../../../utils/_test/render';
import { DeleteProject, DeleteTenant, RemovalBanner, RemovalNote, removing } from '../Removal';

const none = () => undefined;
const removal = (rest: Partial<Removal> = {}): Removal => ({
  state: 'Failed',
  deleted: new Date(Date.now() - 40 * 60 * 1000).toISOString(),
  operation: 'remove-acme-1',
  ...rest,
});
const note = (r: Removal) => markup(React.createElement(RemovalNote, { removal: r, onRestart: none }));
const banner = (r: Removal) =>
  markup(React.createElement(RemovalBanner, { alias: 'Acme', removal: r, onRestart: none }));
const link = 'href="/operations/-/remove-acme-1"';

describe('a Tenant that is being removed', () => {
  it('leads to its Operation for whoever may read it', () => {
    const may = removal({ canOpen: true, canRestart: true });
    [note(may), banner(may)].forEach((html) => expect(html).to.contain(link).and.not.contain('data-action'));
    expect(text(note(may))).to.equal('Removal Failed|Restart or skip its Operation.|Open Operation');
    expect(text(banner(may)))
      .to.contain('Acme|is being removed, and its Operation failed|Deleted|40m ago|Everything still works as before.')
      .and.not.contain('hub admin');
  });

  it('can be restarted by somebody who may not read it, who is told whom to ask', () => {
    const own = removal({ canRestart: true });
    [note(own), banner(own)].forEach((html) => {
      expect(html).to.contain('data-action="restart"').and.not.contain('href');
      expect(text(html)).to.contain('Restart it, or ask a hub admin.');
    });
    const other = removal();
    [note(other), banner(other)].forEach((html) => {
      expect(html).not.to.contain('data-action');
      expect(text(html)).to.contain('Ask a hub admin.');
    });
  });

  it('is not offered a restart again once KubeVela could not', () => {
    const refused = removal({ restartRefused: true });
    [note(refused), banner(refused)].forEach((html) => {
      expect(html).not.to.contain('data-action');
      expect(text(html)).to.contain('It could not be restarted. Ask a hub admin.');
    });
    expect(text(note(removal({ restartRefused: true, canOpen: true })))).to.contain('Restart or skip its Operation.');
  });

  it('says what it waits for, and nothing of a restart while it runs', () => {
    const running = removal({ state: 'Running', canOpen: true });
    expect(text(note(running))).to.equal('Removing|It waits for its Operation.|Open Operation');
    expect(text(banner(running)))
      .to.contain('until its Operation lets it go')
      .and.not.contain('failed');
    const waiting = removal({ state: 'Waiting', operation: undefined, reason: 'waits for Tenant b to go first' });
    expect(text(note(waiting))).to.equal('Removing|Waits for Tenant b to go first');
    expect(text(banner(waiting))).to.contain('Waits for Tenant b to go first.');
    const going = removal({ state: 'Going', operation: undefined });
    expect(text(note(going))).to.equal('Removing');
    expect(text(banner(going))).not.to.contain('as before');
  });

  it('keeps the page up to date, as does one of its children or projects', () => {
    const s = { children: [] } as unknown as TenantSettings;
    expect(removing(s)).to.equal(false);
    expect(removing({ ...s, removal: removal() })).to.equal(true);
    expect(removing({ ...s, projectRemovals: { shop: removal() } })).to.equal(true);
    expect(removing({ ...s, children: [{ name: 'a', alias: 'A', projects: 0, removal: removal() }] })).to.equal(true);
  });
});

describe('deleting a Tenant or a project', () => {
  const hook = { template: 'offboard', step: 'Remove the Tenant' };
  const tenant = (projects: number, h?: typeof hook) =>
    text(markup(React.createElement(DeleteTenant, { alias: 'Acme', projects, hook: h })));

  it('says what goes', () => {
    expect(tenant(3)).to.contain('Its|3|projects go with it.').and.not.contain('runs first');
    expect(tenant(1)).to.contain('project goes with it.');
    expect(tenant(0)).to.equal('Everybody loses their access. What runs in its namespaces stays.');
  });

  it('names what runs first, and the step in which it goes', () => {
    expect(tenant(0, hook))
      .to.contain('offboard|runs first.|Nothing is taken down until it reaches|Remove the Tenant')
      .and.contain('Acme|stays as it is.');
    expect(text(markup(React.createElement(DeleteProject, { name: 'shop', hook })))).to.contain('shop|stays as it is.');
  });
});
