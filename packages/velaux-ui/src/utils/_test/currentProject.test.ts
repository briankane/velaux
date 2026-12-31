import { expect } from 'chai';

import { allProjects, inProject, projectsToPick, resolveProject, projectChanged, projectView, scopedTo } from '../currentProject';

describe('resolveProject', () => {
  it('keeps a project the user may open', () => {
    expect(resolveProject('shop', ['default', 'shop'], false)).to.equal('shop');
  });
  it('falls back to all projects for those who may see them', () => {
    expect(resolveProject('gone', ['default', 'shop'], true)).to.equal(allProjects);
    expect(resolveProject(undefined, ['default'], true)).to.equal(allProjects);
  });
  it('falls back to the first project for everyone else', () => {
    expect(resolveProject('gone', ['default', 'shop'], false)).to.equal('default');
    expect(resolveProject(allProjects, ['shop'], false)).to.equal('shop');
  });
});

describe('projectsToPick', () => {
  it("offers the user's own projects first, then the rest, each once", () => {
    const own = [{ name: 'shop', alias: 'Shop' }];
    const every = [{ name: 'default' }, { name: 'shop', alias: 'Shop' }];
    expect(projectsToPick(own, every)).to.deep.equal([{ name: 'shop', alias: 'Shop' }, { name: 'default' }]);
    expect(projectsToPick(undefined, every).length).to.equal(2);
    expect(projectsToPick(own, undefined)).to.deep.equal(own);
  });
});

describe('inProject', () => {
  it('keeps what belongs to the project, or everything for all projects', () => {
    expect(inProject('shop', 'shop')).to.equal(true);
    expect(inProject('shop', 'default')).to.equal(false);
    expect(inProject(allProjects, 'default')).to.equal(true);
  });
});

describe('projectChanged', () => {
  it('loads again when the project becomes known or another is picked', () => {
    expect(projectChanged({ current: '', resolved: false }, { current: '', resolved: true })).to.equal(true);
    expect(projectChanged({ current: 'shop', resolved: true }, { current: 'default', resolved: true })).to.equal(true);
    expect(projectChanged({ current: 'shop', resolved: true }, { current: 'shop', resolved: true })).to.equal(false);
    expect(projectChanged({ current: '', resolved: false }, { current: '', resolved: false })).to.equal(false);
  });
});

describe('scopedTo', () => {
  const items = [{ project: 'shop' }, { project: 'default' }];
  it('shows nothing until the project is known', () => {
    expect(scopedTo(items, { current: 'shop', resolved: false }, (i) => i.project)).to.deep.equal([]);
  });
  it("shows only the picked project's, or everything for all of them", () => {
    expect(scopedTo(items, { current: 'shop', resolved: true }, (i) => i.project)).to.deep.equal([{ project: 'shop' }]);
    expect(scopedTo(items, { current: '', resolved: true }, (i) => i.project)).to.deep.equal(items);
  });
});

describe('projectView', () => {
  it('waits until the project is known', () => {
    expect(projectView(undefined)).to.equal('unknown');
    expect(projectView({ current: 'shop', resolved: false })).to.equal('unknown');
  });
  it('asks for a project when every project is picked', () => {
    expect(projectView({ current: allProjects, resolved: true })).to.equal('pick');
  });
  it("shows the picked project's own", () => {
    expect(projectView({ current: 'shop', resolved: true })).to.equal('project');
  });
});
