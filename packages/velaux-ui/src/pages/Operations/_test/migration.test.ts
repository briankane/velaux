import '../../../utils/_test/browser';

import { expect } from 'chai';
import React from 'react';

import type { ComponentMigration } from '@velaux/data';

import { markup, text } from '../../../utils/_test/render';
import { MigrationBadge, MigrationDetail } from '../migration';
import { migrationsOf } from '../migrations';

const move = (state: ComponentMigration['state'], operation: string, from = 'aws/v1/bucket'): ComponentMigration => ({
  state,
  operation,
  from,
  to: 'gcp/v1/bucket',
});
const service = (name: string, cluster?: string, migration?: ComponentMigration, namespace = 'shop') => ({
  name,
  cluster,
  namespace,
  migration,
});
const statuses = [
  { envName: 'dev', status: { services: [service('assets', 'dev-1', move('Migrating', 'm-dev', 'aws/v0/bucket'))] } },
  {
    envName: 'prod',
    status: {
      services: [
        service('assets', 'eu', move('MigrationFailed', 'm-eu')),
        service('assets', 'us', move('Migrating', 'm-us')),
        service('assets', 'us', move('Migrating', 'm-us'), 'shop-two'),
        service('assets', 'ap'),
        service('db', 'eu'),
        service('cache', undefined, move('Migrating', 'm-hub')),
      ],
    },
  },
  { envName: 'staging' },
];

describe("A component's change of type", () => {
  it('is each cluster that is part way through it, once', () => {
    expect(migrationsOf('assets', statuses).map((m) => [m.env, m.cluster, m.operation])).to.deep.equal([
      ['dev', 'dev-1', 'm-dev'],
      ['prod', 'eu', 'm-eu'],
      ['prod', 'us', 'm-us'],
    ]);
    expect(migrationsOf('cache', statuses).map((m) => m.cluster)).to.deep.equal(['local']);
    expect(migrationsOf('db', statuses)).to.deep.equal([]);
  });

  it('has the worst of its clusters on the row, and nothing where no type changes', () => {
    const badge = (component: string) =>
      text(markup(React.createElement(MigrationBadge, { migrations: migrationsOf(component, statuses) })));
    expect(badge('assets')).to.equal('Migration Failed');
    expect(badge('cache')).to.equal('Migrating');
    expect(badge('db')).to.equal('');
  });

  const shown = (component: string, linked = true) =>
    markup(
      React.createElement(MigrationDetail, { appName: 'web', migrations: migrationsOf(component, statuses), linked })
    );

  it('is by the types it moves between, each with its Operation', () => {
    const html = shown('assets');
    expect(text(html)).to.contain('aws/v0/bucket|→|gcp/v1/bucket').and.to.contain('aws/v1/bucket|→|gcp/v1/bucket');
    expect(html)
      .to.contain('href="/applications/web/operations/dev/m-dev"')
      .and.to.contain('href="/applications/web/operations/prod/m-eu"');
  });

  it('says what may be done only where it failed', () => {
    expect(text(shown('assets'))).to.contain('the old type still runs');
    expect(shown('assets')).to.contain('href="/applications/web/revisions"');
    expect(text(shown('cache'))).not.to.contain('the old type still runs');
    expect(shown('db')).to.equal('');
  });

  const inner = [
    {
      envName: 'prod',
      status: {
        services: [
          service('shop', 'eu'),
          service('shop/store', 'eu', move('MigrationFailed', 'm-store')),
          service('shop/db', 'eu', move('Migrating', 'm-db')),
          service('shopping/store', 'eu', move('Migrating', 'm-other')),
        ],
      },
    },
  ];

  it('is on the component where a part of it changes type, and names the part', () => {
    const migrations = migrationsOf('shop', inner);
    expect(migrations.map((m) => [m.part, m.operation])).to.deep.equal([
      ['shop/store', 'm-store'],
      ['shop/db', 'm-db'],
    ]);
    const html = markup(React.createElement(MigrationDetail, { appName: 'web', migrations, linked: true }));
    expect(text(html)).to.contain('shop/store|aws/v1/bucket|→|gcp/v1/bucket').and.to.contain('shop/db|aws/v1/bucket');
    expect(text(html)).to.contain('Restart or skip the Operation.');
    expect(html).not.to.contain('/revisions');
  });

  it('names the Operation where its page is not to be had', () => {
    const html = shown('cache', false);
    expect(html).not.to.contain('href=');
    expect(text(html)).to.contain('m-hub');
  });
});
