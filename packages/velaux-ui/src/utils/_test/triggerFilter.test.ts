import { expect } from 'chai';

import { suggestFilled } from '../../extends/ExpressionEditor/completion';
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
