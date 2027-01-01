import { expect } from 'chai';

import { allProjects } from '../currentProject';
import { countsHere, hubRoles, nowOpen, offeredRoles, shownSession } from '../sessions';

const role = (project: string | undefined, name: string) => ({ project, name, namespaces: [] });
const held = (project: string, name: string, phase = 'Open') => ({
  project,
  name,
  phase,
  namespace: project,
  role: 'support',
});

describe('offeredRoles', () => {
  const names = (groups: ReturnType<typeof offeredRoles>) =>
    groups.map((g) => [g.project, ...g.roles.map((r) => r.name)].join(' '));
  it('offers somebody in no project what other projects let them assume', () => {
    expect(names(offeredRoles(allProjects, [role('quotes', 'support'), role('claims', 'support')]))).to.eql([
      'claims support',
      'quotes support',
    ]);
  });
  it("puts the picked project's first, with what only its own list has, and the hub's last", () => {
    const everywhere = [role(hubRoles, 'clusters-full'), role('bank', 'support'), role('shop', 'developer')];
    const here = [role('shop', 'developer'), role('shop', 'admin')];
    expect(names(offeredRoles('shop', everywhere, here))).to.eql([
      'shop admin developer',
      'bank support',
      '_hub clusters-full',
    ]);
  });
  it('offers nothing with nothing to assume', () => {
    expect(offeredRoles('shop')).to.eql([]);
  });
});

describe('shownSession', () => {
  it('shows the one that counts here, then an open one', () => {
    const all = [held('bank', 'a', 'Pending'), held('claims', 'b'), held('shop', 'c', 'Pending')];
    expect(shownSession('shop', all)?.name).to.equal('c');
    expect(shownSession('quotes', all)?.name).to.equal('b');
    expect(shownSession(allProjects, [])).to.equal(undefined);
  });
  it('counts one over the whole hub in every project', () => {
    expect(countsHere('shop', held(hubRoles, 'x'))).to.equal(true);
    expect(countsHere(allProjects, held(hubRoles, 'x'))).to.equal(true);
    expect(countsHere(allProjects, held('shop', 'x'))).to.equal(false);
    expect(countsHere('bank', held('shop', 'x'))).to.equal(false);
  });
});

describe('nowOpen', () => {
  it('changes when one opens or ends, and not with their order', () => {
    const a = held('a', '1');
    const b = held('b', '2');
    expect(nowOpen([a, b])).to.equal(nowOpen([b, a]));
    expect(nowOpen([a, { ...b, phase: 'Pending' }])).to.equal(nowOpen([a]));
    expect(nowOpen([a])).not.to.equal(nowOpen([a, b]));
  });
});
