import { Link } from 'dva/router';
import React, { useEffect, useState } from 'react';

import { previewRollout } from '../../api/clusterInfra';
import type { Tone } from '../../components/StatusBadge';
import { countOf, lostWith } from './data';
import { DataList } from './data-list';
import { clusterLink, poolLink, rolloutLink, rolloutState } from './model';
import { Badge, Heads, say, t } from './shared';
import type { BlueprintRef, PreviewChange, RolloutPreview } from './types';

const states: Record<PreviewChange['what'], { tone: Tone; label: string }> = {
  replaced: { tone: 'suspended', label: 'Replaced' },
  updated: { tone: 'healthy', label: 'Updated in Place' },
  skipped: { tone: 'neutral', label: 'Not Moved' },
  waiting: { tone: 'suspended', label: 'Waiting' },
  failed: { tone: 'failed', label: 'Not Supported' },
};

// usePreview is what a rollout to targets does to each cluster, or nothing until that is known.
export function usePreview(namespace: string | undefined, targets: BlueprintRef[]) {
  const [read, setRead] = useState<{ of: string; failure?: string } & Partial<RolloutPreview>>();
  const of = JSON.stringify({ namespace, targets });
  useEffect(() => {
    const request = JSON.parse(of);
    if (!request.targets.length) {
      return undefined;
    }
    let gone = false;
    previewRollout(request)
      .then((r) => !gone && setRead({ ...r, of, changes: r?.changes || [] }))
      .catch((e: any) => !gone && setRead({ of, failure: e?.Message || t('Could not load the preview') }));
    return () => {
      gone = true;
    };
  }, [of]);
  return read?.of === of ? read : undefined;
}

// Preview is how many clusters a rollout replaces, updates and leaves, and which.
export const Preview = (props: { of: ReturnType<typeof usePreview>; namespace?: string }) => {
  const { changes, failure, lossesUnknown, data = [], waitsFor = [] } = props.of || {};
  if (failure) {
    return <div className="op-notice ci-notice tone-failed">{failure}</div>;
  }
  if (!changes) {
    return <div className="ci-none">{t('Loading')}</div>;
  }
  const replaced = countOf(changes, 'replaced');
  const lost = lostWith(changes);
  const box = (n: number, label: string) => (
    <div data-count={label}>
      <strong>{n}</strong>
      <span>{t(label)}</span>
    </div>
  );
  return (
    <div className="ci-preview">
      {!!waitsFor.length && (
        <>
          <div className="op-line tone-suspended ci-in-dialog" data-ahead={waitsFor.length}>
            <strong>
              {waitsFor.length === 1
                ? t('This rollout waits until another one finishes.')
                : say('This rollout waits until {{count}} others finish.', { count: waitsFor.length })}
            </strong>
          </div>
          <div className="row-list ci-ahead-list">
            <Heads of={['Rollout', 'Status', 'Clusters']} />
            {waitsFor.map((r) => (
              <div className="row-list-row" key={r.name}>
                <div className="row-list-main">
                  <Link className="row-list-title" target="_blank" to={rolloutLink(r.name, props.namespace)}>
                    {r.name}
                  </Link>
                  <span>
                    <Badge state={rolloutState(r.phase)} />
                  </span>
                  <span className="row-list-type">{(r.clusters || []).join(', ') || '-'}</span>
                </div>
              </div>
            ))}
          </div>
        </>
      )}
      <div className="ci-preview-counts">
        {box(replaced, 'Replaced')}
        {box(countOf(changes, 'updated'), 'Updated in Place')}
        {box(countOf(changes, 'skipped', 'waiting', 'failed'), 'Not Moved')}
      </div>
      {!!changes.length && (
        <div className="row-list ci-preview-list">
          <Heads of={['Pool or Cluster', 'Clusters', 'Current', 'What Happens', 'Why']} />
          {changes.map((c, i) => (
            <div className="row-list-row" key={`${c.kind || ''}/${c.name}/${i}`} data-change={c.name}>
              <div className="row-list-main">
                <Link
                  className="row-list-title"
                  target="_blank"
                  to={c.kind ? poolLink(c.name, props.namespace) : clusterLink(c.name)}
                >
                  {c.name}
                </Link>
                <span>{c.clusters}</span>
                <span className="row-list-type">{c.from ? `v${c.from}` : '-'}</span>
                <span>
                  <Badge state={states[c.what]} />
                </span>
                <span className="row-list-type">
                  {[c.runsFirst && say('{{name}} runs first', { name: c.runsFirst }), c.why]
                    .filter(Boolean)
                    .join('. ') || '-'}
                </span>
              </div>
            </div>
          ))}
        </div>
      )}
      {replaced > 0 && (
        <div className="op-line tone-suspended ci-in-dialog">
          <strong>
            {replaced === 1
              ? t('1 cluster will be replaced.')
              : say('{{count}} clusters will be replaced.', { count: replaced })}
          </strong>{' '}
          {lost && t(lost)} {!!data.length && t('Those with data stay until it is moved or deleted.')}
        </div>
      )}
      {!!data.length && <DataList of={data} />}
      {lossesUnknown && (
        <div className="op-line tone-suspended ci-in-dialog" data-unknown="losses">
          <strong>{t('Could not check which applications would lose a plane they need.')}</strong>{' '}
          {t('KubeVela checks when the rollout starts.')}
        </div>
      )}
    </div>
  );
};
