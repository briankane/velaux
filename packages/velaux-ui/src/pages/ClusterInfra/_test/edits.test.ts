import { expect } from 'chai';

import {
  behind,
  canFollow,
  changesBySection,
  changeTexts,
  definitionsOf,
  dropComponent,
  dropPlane,
  isVersion,
  markOf,
  moveTo,
  nextVersion,
  parameterDefault,
  putNamed,
  settingsForm,
  usersOf,
} from '../edits';
import type { Blueprint, Plane, WrittenPlane } from '../types';

const t = (s: string) => s;

describe('the version to publish', () => {
  it('is the next minor one, or the first', () => {
    expect(nextVersion('v3.2.5')).to.equal('v3.3.0');
    expect(nextVersion('v1.9.0-rc.1')).to.equal('v1.10.0');
    expect(nextVersion()).to.equal('v1.0.0');
  });
  it('is three numbers', () => {
    ['v1.2.3', '1.2.3', '1.2.3-rc.1', ' v1.0.0 '].forEach((v) => expect(isVersion(v), v).to.equal(true));
    ['', 'v1', '1.2', '01.2.3', 'latest'].forEach((v) => expect(isVersion(v), v).to.equal(false));
  });
});

describe('what changed', () => {
  it('names a detail as the page does', () => {
    const one = (name: string, path: string) =>
      changeTexts(
        { section: 'details', name, kind: 'changed', fields: [{ path, kind: 'changed', from: 'a', to: 'b' }] },
        t
      );
    expect(one('requirements', 'kubernetes.minVersion')).to.eql(['Minimum Kubernetes Version a → b']);
    expect(one('inPlace', 'from')).to.eql(['From Version a → b']);
    expect(one('inPlace', 'parameters')).to.eql(['Updated in Place a → b']);
    expect(one('namespace', '')).to.eql(['Namespace a → b']);
  });
  it('says a version, a value, and only the name where the value is not shown', () => {
    const fields = [
      { path: 'ref.revision', kind: 'changed' as const, from: 'ingress-v3.2.0', to: 'ingress-v3.3.0' },
      { path: 'properties.replicas', kind: 'changed' as const, from: 2, to: 3 },
      { path: 'properties.password', kind: 'changed' as const },
    ];
    expect(changeTexts({ section: 'planes', name: 'ingress', kind: 'changed', fields }, t)).to.deep.equal([
      'ingress v3.2.0 → v3.3.0',
      'ingress: replicas 2 → 3',
      'ingress: password changed',
    ]);
    expect(changeTexts({ section: 'planes', name: 'dns', kind: 'added' }, t)).to.deep.equal(['Added dns']);
    const revision = (of: { from?: string; to?: string }) =>
      changeTexts(
        {
          section: 'planes',
          name: 'dns',
          kind: 'changed',
          fields: [{ path: 'ref.revision', kind: of.to ? 'added' : 'removed', ...of }],
        },
        t
      );
    expect(revision({ from: 'dns-v1.0.0' })).to.deep.equal(['dns v1.0.0 → Latest When Published']);
    expect(revision({ to: 'dns-v1.0.0' })).to.deep.equal(['dns Latest When Published → v1.0.0']);
  });
  it('says when a source is applied, and which trait', () => {
    const source = { section: 'sources', name: 'list', kind: 'changed' as const };
    const to = (v?: boolean) =>
      changeTexts({ ...source, fields: [{ path: 'autoUpdate', kind: v ? 'added' : 'removed', to: v }] }, t);
    expect(to(true)).to.deep.equal(['list: changes applied automatically']);
    expect(to()).to.deep.equal(['list: changes applied when the plane next runs']);
    const fields = [{ path: 'traits.pdb', kind: 'added' as const }];
    expect(changeTexts({ section: 'components', name: 'web', kind: 'changed', fields }, t)).to.deep.equal([
      'web: trait added pdb',
    ]);
  });
  it('keeps the changes of a section together', () => {
    const all = changesBySection(
      [
        { section: 'components', name: 'a', kind: 'added' },
        { section: 'sources', name: 'b', kind: 'removed' },
        { section: 'components', name: 'c', kind: 'removed' },
      ],
      t
    );
    expect(all).to.deep.equal([
      { section: 'components', texts: ['Added a', 'Removed c'] },
      { section: 'sources', texts: ['Removed b'] },
    ]);
  });
  it('marks a row', () => {
    const now = { changes: [{ section: 'components', name: 'a', kind: 'added' as const }] };
    expect(markOf(now, 'components', 'a')).to.equal('Added');
    expect(markOf(now, 'sources', 'a')).to.equal(undefined);
  });
});

const plane: WrittenPlane = {
  components: [
    { name: 'crds', type: 'k8s-objects' },
    { name: 'gateway', type: 'helmchart', dependsOn: ['crds'] },
    { name: 'dns', type: 'k8s-objects', dependsOn: ['crds', 'gateway'] },
  ],
  outputs: [{ name: 'address', valueFrom: { component: 'gateway', fieldPath: 'status.address' } }],
};

describe('editing the parts', () => {
  it('replaces one of the same name where it is, and adds others at the end', () => {
    const all = [
      { name: 'a', v: 1 },
      { name: 'b', v: 1 },
    ];
    expect(putNamed(all, { name: 'a', v: 2 }).map((x) => `${x.name}${x.v}`)).to.deep.equal(['a2', 'b1']);
    expect(putNamed(all, { name: 'c', v: 1 }).map((x) => x.name)).to.deep.equal(['a', 'b', 'c']);
  });
  it('takes a removed part out of what waits for it', () => {
    const left = dropComponent(plane, 'crds').components;
    expect(left.map((c) => [c.name, c.dependsOn])).to.deep.equal([
      ['gateway', undefined],
      ['dns', ['gateway']],
    ]);
    const planes = [
      { name: 'a', ref: { name: 'a' } },
      { name: 'b', ref: { name: 'b' }, dependsOn: ['a'] },
    ];
    expect(dropPlane({ planes }, 'a').planes).to.deep.equal([{ name: 'b', ref: { name: 'b' }, dependsOn: undefined }]);
  });
  it('knows the outputs that read a component', () => {
    expect(usersOf(plane, 'gateway')).to.deep.equal(['address']);
    expect(usersOf(plane, 'dns')).to.deep.equal([]);
  });
  it('offers nothing that would wait for itself', () => {
    expect(canFollow(plane.components, 'gateway')).to.deep.equal(['crds']);
    expect(canFollow(plane.components, 'dns')).to.deep.equal(['crds', 'gateway']);
    expect(canFollow(plane.components)).to.deep.equal(['crds', 'gateway', 'dns']);
  });
});

describe('a published plane and the blueprints that use it', () => {
  const uses = (name: string, namespace: string, revision?: string) =>
    ({
      metadata: { name, namespace },
      unpublished: { spec: { planes: [{ name: 'in', ref: { name: 'ingress', revision } }] } },
    } as unknown as Blueprint);
  const of = { metadata: { name: 'ingress', namespace: 'vela-system' } } as Plane;
  it('finds those on another version, in its namespace, and none that takes the newest', () => {
    const all = [
      uses('old', 'vela-system', 'ingress-v1.0.0'),
      uses('current', 'vela-system', 'ingress-v1.1.0'),
      uses('newest', 'vela-system'),
      uses('elsewhere', 'other', 'ingress-v1.0.0'),
    ];
    expect(behind(all, of, 'ingress-v1.1.0').map((b) => b.metadata.name)).to.deep.equal(['old']);
  });
  it('moves the plane and keeps its settings', () => {
    const spec = {
      planes: [
        { name: 'in', ref: { name: 'ingress', revision: 'ingress-v1.0.0' }, properties: { replicas: 2 } },
        { name: 'dns', ref: { name: 'dns', revision: 'dns-v1.0.0' } },
      ],
    };
    expect(moveTo(spec, 'ingress', 'ingress-v1.1.0').planes).to.deep.equal([
      { name: 'in', ref: { name: 'ingress', revision: 'ingress-v1.1.0' }, properties: { replicas: 2 } },
      { name: 'dns', ref: { name: 'dns', revision: 'dns-v1.0.0' } },
    ]);
  });
  it('lists its definitions once each, by version', () => {
    const spec = {
      components: [
        { name: 'a', type: 'helmchart@v1.2.0', traits: ['scaler'] },
        { name: 'b', type: 'helmchart@v1.2.0' },
        { name: 'c', type: 'gateway/v1alpha1/rate-limit' },
      ],
    };
    expect(definitionsOf(spec, 'Latest')).to.deep.equal([
      'helmchart v1.2.0',
      'scaler Latest',
      'gateway/v1alpha1/rate-limit',
    ]);
  });
});

describe('parameters', () => {
  it('make a form where all are plain and nothing else is set', () => {
    const all = [{ name: 'replicas', type: 'int' as const, required: true }];
    expect(settingsForm(all)?.map((f) => [f.jsonKey, f.uiType, f.validate.required])).to.deep.equal([
      ['replicas', 'Number', true],
    ]);
    expect(settingsForm([])).to.deep.equal([]);
    expect(settingsForm([{ name: 'nested' }])).to.equal(undefined);
    expect(settingsForm(all, { other: 1 })).to.equal(undefined);
  });
  it('read a default for the type', () => {
    expect(parameterDefault('int', '3')).to.equal(3);
    expect(parameterDefault('int', '3.5')).to.equal(null);
    expect(parameterDefault('number', '3.5')).to.equal(3.5);
    expect(parameterDefault('bool', 'false')).to.equal(false);
    expect(parameterDefault('bool', 'no')).to.equal(null);
    expect(parameterDefault('string', 'a b')).to.equal('a b');
    expect(parameterDefault('string', ' ')).to.equal(undefined);
  });
});
