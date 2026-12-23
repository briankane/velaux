import { expect } from 'chai';

import { kindText, ruleLines, ruleSummary, ruleTitle } from '../platformRules';

describe('what a rule of the Platform allows', () => {
  const crossplane = {
    kind: 'cluster' as const,
    name: 'crossplane',
    write: [{ kind: '*.aws.upbound.io', names: ['*'] }],
    read: ['Namespace.v1'],
    clusters: ['dev'],
    ownNames: true,
  };

  it('names a kind as people say it', () => {
    expect(kindText('StorageClass.v1.storage.k8s.io')).to.equal('StorageClass');
    expect(kindText('*.aws.upbound.io')).to.equal('Any aws.upbound.io');
  });

  it('says what may be written, under which names, and where', () => {
    expect(ruleLines(crossplane, 'payments')).to.deep.equal([
      { label: 'Write', text: 'Any aws.upbound.io, named payments-*' },
      { label: 'Read', text: 'Namespace' },
      { label: 'Clusters', text: 'dev' },
    ]);
    const role = { kind: 'cluster' as const, name: 'r', write: [{ kind: 'ClusterRole.v1.x', names: ['a', 'b'] }] };
    expect(ruleLines(role)).to.deep.equal([{ label: 'Write', text: 'ClusterRole: a, b' }]);
  });

  it('sums a rule up beside its title', () => {
    expect(ruleSummary(crossplane)).to.equal('2 Kinds');
    expect(ruleSummary({ kind: 'cluster', name: 's', write: [{ kind: 'StorageClass.v1.x' }] })).to.equal(
      'StorageClass'
    );
    expect(ruleSummary({ kind: 'namespace', name: 'm', namespaces: ['monitoring'], read: ['ConfigMap.v1'] })).to.equal(
      'monitoring'
    );
    expect(ruleTitle(crossplane)).to.equal('crossplane');
    expect(ruleTitle({ ...crossplane, title: 'AWS' })).to.equal('AWS');
  });
});
