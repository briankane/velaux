import { expect } from 'chai';

import { examplePath, notFilled, suggestFilled } from '../../extends/ExpressionEditor/completion';
import { variable } from '../../pages/ClusterInfra/edits';
import { eventVariables, suggestFilter } from '../../pages/ClusterInfra/filter';

const labels = (type: string, before: string, kind?: string) =>
  suggestFilter(before, eventVariables(type, kind)).items.map((i) => i.label);

describe('suggestFilter', () => {
  it('starts with the event, or a $( ) expression', () => {
    expect(labels('resource-watcher', '')).deep.equal(['context', 'context.data', 'context.event.type', '$( )']);
    expect(labels('cronjob', '')).deep.equal(['context', 'context.data', '$( )']);
    expect(labels('resource-watcher', 'context.data.kind == "A" && ')).not.include('$( )');
  });
  it('walks what a source sends', () => {
    expect(labels('resource-watcher', 'context.')).deep.equal([
      'data',
      'event',
      'changed',
      'old',
      'timestamp',
      'sourceType',
    ]);
    expect(labels('resource-watcher', 'context.data.', 'Certificate')).include.members(['metadata', 'spec', 'status']);
    expect(labels('resource-watcher', '!context.old.metadata.')).include('labels');
    expect(labels('cronjob', 'context.data.')).deep.equal(['schedule', 'timeZone', 'timeFired']);
    expect(labels('cronjob', 'context.')).not.include('changed');
  });
  it('knows that a ConfigMap has data and no status', () => {
    expect(labels('resource-watcher', 'context.data.', 'ConfigMap')).include('data').not.include('status');
  });
  it('offers the events there are, and nothing else in a string', () => {
    expect(labels('resource-watcher', 'context.event.type == "')).deep.equal(['create', 'update', 'delete']);
    expect(labels('resource-watcher', 'context.data.kind == "con')).deep.equal([]);
  });
  it('offers CEL in a $( ) that is the whole filter', () => {
    expect(labels('resource-watcher', '$(')).include.members(['context', 'has']).not.include('source');
    expect(labels('resource-watcher', '$(context.event.')).deep.equal(['type', 'cluster']);
    expect(labels('resource-watcher', '"$(context.')).deep.equal([]);
  });
});

describe('suggestFilled', () => {
  const vars = [
    variable('context', 'object', undefined, [variable('cluster', 'object', undefined, [variable('name', 'string')])]),
  ];
  it('offers paths and no functions, since KubeVela only looks a path up', () => {
    expect(suggestFilled('queue: $(', vars).items.map((i) => i.label)).deep.equal(['context']);
    expect(suggestFilled('queue: $(context.cluster.na', vars)).deep.include({ replace: 2 });
  });
  it('starts a $( ) from a $, and is otherwise silent', () => {
    expect(suggestFilled('queue: $', vars)).deep.include({ replace: 1 });
    expect(suggestFilled('queue: $$', vars).items).deep.equal([]);
    expect(suggestFilled('queue: ', vars).items).deep.equal([]);
    expect(suggestFilled('queue: $(context.cluster.name)-', vars).items).deep.equal([]);
  });
});

describe('notFilled', () => {
  const found = (text: string) => notFilled(text).map(([start, end]) => text.substring(start, end));
  it('passes the paths that a plane fills in', () => {
    expect(found('$(context.cluster.name)-$(parameter.size) $(source.registry.data.with-hyphen)')).deep.equal([]);
    expect(found('plain')).deep.equal([]);
  });
  it('finds what is no path, and only that', () => {
    expect(found('$(context.cluster.name) $(size(context.cluster.name))')).deep.equal([
      '$(size(context.cluster.name))',
    ]);
    [
      '$( context.cluster.name )',
      '$(context.a["b"])',
      '$(POD_NAME)',
      '$(context)',
      "$(has(source.a.b) ? 'y' : 'n')",
    ].forEach((text) => expect(found(text)).deep.equal([text]));
  });
  it('says nothing of one still being written, or of $$( )', () => {
    expect(found('$(context.')).deep.equal([]);
    expect(found('$(size(context.cluster.name)')).deep.equal([]);
    expect(found('$$(POD_NAME)')).deep.equal([]);
  });
});

describe('examplePath', () => {
  const named = (of: string) => [
    variable('context', 'object', undefined, [variable(of, 'object', undefined, [variable('name', 'string')])]),
  ];
  it('is one that can be read', () => {
    expect(examplePath(named('infrastructure'))).equal('$(context.infrastructure.name)');
    expect(examplePath(named('cluster'))).equal('$(context.cluster.name)');
  });
});
