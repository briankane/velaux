import { expect } from 'chai';

import { movesClusters, planeChanges, versionOf } from '../model';
import type { BlueprintPlane } from '../types';

const plane = (name: string, version: string, extra?: Partial<BlueprintPlane>): BlueprintPlane => ({
  name,
  ref: { name, revision: `${name}-v${version}` },
  ...extra,
});
const kinds = (from: BlueprintPlane[] | undefined, to: BlueprintPlane[]) =>
  planeChanges(from && { planes: from }, { planes: to }).map((c) => `${c.name}:${c.kind}`);

describe('planeChanges', () => {
  it('tells a plane that came, went, changed version, changed settings, or stayed', () => {
    expect(
      kinds(
        [plane('net', '1.0.0'), plane('dns', '1.0.0'), plane('old', '1.0.0'), plane('log', '1.0.0')],
        [
          plane('net', '1.1.0'),
          plane('dns', '1.0.0', { values: { ttl: 5 } }),
          plane('new', '1.0.0'),
          plane('log', '1.0.0'),
        ]
      )
    ).to.eql(['net:version', 'dns:settings', 'new:added', 'log:same', 'old:removed']);
  });

  it('sees a plane swapped for another, or put after another, under one name', () => {
    expect(
      kinds([plane('net', '1.0.0')], [plane('net', '1.0.0', { ref: { name: 'x', revision: 'net-v1.0.0' } })])
    ).to.eql(['net:settings']);
    expect(
      kinds(
        [plane('a', '1.0.0'), plane('b', '1.0.0')],
        [plane('a', '1.0.0'), plane('b', '1.0.0', { dependsOn: ['a'] })]
      )
    ).to.eql(['a:same', 'b:settings']);
  });

  it('does not count the order dependencies are written in', () => {
    const both = [plane('a', '1.0.0'), plane('b', '1.0.0')];
    expect(
      kinds(
        [...both, plane('c', '1.0.0', { dependsOn: ['a', 'b'] })],
        [...both, plane('c', '1.0.0', { dependsOn: ['b', 'a'] })]
      )
    ).to.eql(['a:same', 'b:same', 'c:same']);
  });

  it('has every plane as added where there is nothing before', () => {
    expect(kinds(undefined, [plane('a', '1.0.0')])).to.eql(['a:added']);
  });
});

describe('movesClusters', () => {
  it('looks in groups too', () => {
    const roll = { name: 'r', type: 'roll-clusters' };
    expect(movesClusters([{ name: 's', type: 'suspend' }])).to.equal(false);
    expect(movesClusters([roll])).to.equal(true);
    expect(movesClusters([{ name: 'g', type: 'step-group', subSteps: [roll] }])).to.equal(true);
  });
});

describe('versionOf', () => {
  it('keeps what is after the name, pre-releases too', () => {
    expect(versionOf('production-v2.5.0')).to.equal('v2.5.0');
    expect(versionOf('production-v2.5.0-rc.1')).to.equal('v2.5.0-rc.1');
    expect(versionOf(undefined)).to.equal('');
  });
});
