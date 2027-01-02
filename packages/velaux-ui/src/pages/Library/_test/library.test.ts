import { expect } from 'chai';

import {
  aboutOf,
  carriedOver,
  categoriesOf,
  configsNamed,
  filterTemplates,
  installedAs,
  madeBy,
  nameProblem,
  requestOf,
  sentence,
  startingAt,
  wholeOf,
} from '../library';

const redis = { name: 'redis', title: 'Redis', category: 'database', tags: ['cache'], version: '1.0.0', versions: [] };
const web = { name: 'web', description: 'A service with a route', category: 'web', version: '1.0.0', versions: [] };

describe('the Library', () => {
  it('finds templates by every word, in any of what they say', () => {
    const names = (q: string, c = '') => filterTemplates([redis, web], q, c).map((t) => t.name);
    expect(names('')).to.deep.equal(['redis', 'web']);
    expect(names('CACHE')).to.deep.equal(['redis']);
    expect(names('route service')).to.deep.equal(['web']);
    expect(names('route redis')).to.deep.equal([]);
    expect(names('', 'database')).to.deep.equal(['redis']);
    expect(categoriesOf([web, redis, redis, { ...web, category: undefined }])).to.deep.equal(['database', 'web']);
  });

  it('says what is wrong with a name', () => {
    expect(nameProblem('orders-db')).to.equal('');
    expect(nameProblem('')).to.equal('Enter a name');
    ['Orders', '-a', 'a_b', 'a'.repeat(64)].forEach((n) => expect(nameProblem(n), n).to.not.equal(''));
  });

  it('chooses where it goes only where there is no choice', () => {
    const d = (name: string) => ({ name, cluster: name, namespace: 'shop' });
    expect(startingAt([{ destinations: [d('a')] }])).to.deep.equal({ env: undefined, destinations: ['a'] });
    expect(startingAt([{ destinations: [d('a'), d('b')] }]).destinations).to.deep.equal([]);
    expect(startingAt([{ env: 'dev' }, { env: 'prod' }]).env).to.equal('dev');
    expect(startingAt([])).to.deep.equal({ env: undefined, destinations: [] });
  });

  it('asks for what was filled in, and leaves the rest to the template', () => {
    expect(
      requestOf({ name: 'cache', version: '1.0.0', destinations: [], parameters: { a: 0, b: false, c: '', d: undefined } })
    ).to.deep.equal({
      name: 'cache',
      version: '1.0.0',
      env: undefined,
      destinations: undefined,
      parameters: { a: 0, b: false },
    });
  });

  it('reads a template with no parameters', () => {
    const whole = wholeOf({ ...web, uiSchema: null, places: null } as any);
    expect(whole.uiSchema).to.deep.equal([]);
    expect(whole.places).to.deep.equal([]);
  });

  it('keeps what another version still takes', () => {
    expect(carriedOver({ size: 'small', gone: 1 }, [{ jsonKey: 'size' } as any])).to.deep.equal({ size: 'small' });
  });

  it("finds the project's Configs the parameters name", () => {
    const p = (jsonKey: string, optionsFrom?: string, subParameters?: any[]) =>
      ({ jsonKey, style: { optionsFrom }, subParameters } as any);
    const asks = [
      p('login', 'configs:db-login'),
      p('shared', 'configs:db-login;scope=shared'),
      p('cluster', 'clusters'),
      p('users', undefined, [p('login', 'configs:db-login')]),
    ];
    const filled = { login: 'a', shared: 'b', cluster: 'c', users: [{ login: 'd' }, { login: 'a' }, {}] };
    expect(configsNamed(asks, filled)).to.deep.equal(['a', 'd']);
    expect(configsNamed(asks, {})).to.deep.equal([]);
  });

  it('groups what is made by its component', () => {
    const o = (component: string | undefined, name: string) => ({ kind: 'Service', name, component });
    expect(madeBy([o('a', '1'), o('b', '2'), o('a', '3'), o(undefined, '4')])).to.deep.equal([
      { component: 'a', objects: [o('a', '1'), o('a', '3')] },
      { component: 'b', objects: [o('b', '2')] },
      { component: '', objects: [o(undefined, '4')] },
    ]);
  });

  it('says what the hub answered as a sentence', () => {
    expect(sentence('the project has none')).to.equal('The project has none');
    expect(sentence()).to.equal('');
  });

  it('leaves out the heading that only names the template', () => {
    expect(aboutOf('# Redis\n\nA cache.\n\n# Backups\n')).to.equal('A cache.\n\n# Backups');
    expect(aboutOf('# Redis')).to.equal('');
    expect(aboutOf('## Use\nIt')).to.equal('## Use\nIt');
    expect(aboutOf()).to.equal('');
  });

  it('finds the install among the applications by its name and namespace on the hub', () => {
    const app = (name: string, alias: string, ns: string) =>
      ({ name, alias, labels: { 'ux.oam.dev/from-namespace': ns } } as any);
    const apps = [app('cache', 'cache', 'team-a'), app('cache-team-b', 'cache', 'team-b')];
    expect(installedAs(apps, { name: 'cache', namespace: 'team-b' })?.name).to.equal('cache-team-b');
    expect(installedAs(apps, { name: 'cache', namespace: 'team-c' })).to.equal(undefined);
  });
});
