import { Checkbox, Dropdown, Input, Select } from '@alifd/next';
import { Link } from 'dva/router';
import React, { useEffect, useState } from 'react';
import { AiOutlineDown, AiOutlineRight } from 'react-icons/ai';
import { BsGear } from 'react-icons/bs';

import { listOffers } from '../../api/operation';
import Empty from '../../components/Empty';
import { RowAction } from '../../components/RowAction';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { locale } from '../../utils/locale';
import { useCapabilities } from '../../utils/useCapabilities';
import { operationLink } from './model';
import { isPlaced, keyOf, kinds, nameOf } from './place';
import type { On } from './place';
import type { Choice, Filled } from './offers';
import {
  account,
  aheadIn,
  approvers,
  choicesOf,
  clustersShown,
  clustersWith,
  groupsOf,
  howLong,
  irreversible,
  keeping,
  labelChoices,
  planOf,
  ticked,
  titleOf,
  toldOf,
} from './offers';
import { sentence } from './restarts';
import { ImpactTag } from './steps';
import type { ListedOffers, Offer, OfferDetail, RunCheck } from './types';
import './index.less';

// useOffers is what the person may run on an application or on clusters. It is nothing where the hub runs no Operations, or where they may
// run none.
export function useOffers(on?: On): ListedOffers & { known?: boolean } {
  const { operations } = useCapabilities();
  const [listed, setListed] = useState<ListedOffers & { known?: boolean }>({ offers: [], unreadable: [] });
  const key = keyOf(on);
  useEffect(() => {
    setListed({ offers: [], unreadable: [] });
    if (!operations || !on) {
      return undefined;
    }
    let live = true;
    listOffers(on).then(
      (l) => live && setListed({ ...l, known: true }),
      () => undefined
    );
    return () => {
      live = false;
    };
    // key says all that on does.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [operations, key]);
  return listed;
}

const people = (n: number) => i18n.t(n === 1 ? 'person' : 'people');

// waitsOf is what a run waits for before it does anything, in a few words each.
export const waitsOf = (o: Offer): string[] => {
  const a = approvers(o.approval);
  return [
    a && `${i18n.t(a.perhaps ? 'May need approval by up to' : 'Needs approval by')} ${a.people} ${people(a.people)}`,
    o.startDelay && `${i18n.t('Starts after')} ${howLong(o.startDelay)}`,
    o.startSuspended && i18n.t('Waits to be started'),
  ].filter(Boolean) as string[];
};

export const OfferRow = (props: { choice: Choice; onPick: () => void }) => {
  const o = props.choice.offers[0];
  const waits = waitsOf(o);
  return (
    <button type="button" className="op-offer" onClick={props.onPick} data-offer={o.name}>
      <span className="op-offer-head">
        <span className="op-offer-name">{o.name}</span>
        <ImpactTag impact={o.impact} always />
      </span>
      {o.description && <span className="op-offer-description">{o.description}</span>}
      {waits.length > 0 && <span className="op-offer-waits">{waits.join(' · ')}</span>}
    </button>
  );
};

// OperationsMenu is a component row's Run Operation action. It shows only where the person may run one on it.
export const OperationsMenu = (props: { offers: Offer[]; component: string; onPick: (choice: Choice) => void }) => {
  const [visible, setVisible] = useState(false);
  const choices = choicesOf(props.offers, props.component);
  if (choices.length === 0) {
    return null;
  }
  return (
    <Dropdown
      visible={visible}
      onVisibleChange={setVisible}
      triggerType="click"
      align="tr br"
      trigger={<RowAction icon={<BsGear />} label="Run Operation" />}
    >
      <div className="op-menu">
        <div className="op-menu-head">
          <Translation>Run on</Translation> <strong>{props.component}</strong>
        </div>
        {choices.map((c) => (
          <OfferRow
            key={c.name}
            choice={c}
            onPick={() => {
              setVisible(false);
              props.onPick(c);
            }}
          />
        ))}
      </div>
    </Dropdown>
  );
};

// Picker lists what may be run on the application and on each of its components, or on clusters.
export const Picker = (props: { on: On; listed: ListedOffers; onPick: (choice: Choice) => void }) => {
  const [query, setQuery] = useState('');
  const { offers, unreadable } = props.listed;
  const groups = groupsOf(offers, query);
  return (
    <div className="op-picker">
      {unreadable.length > 0 && (
        <div className="op-line tone-suspended">
          <Translation>Couldn&apos;t read what may be run in</Translation> {unreadable.join(', ')}.
        </div>
      )}
      <Input hasClear placeholder={i18n.t('Search')} value={query} onChange={(v: string) => setQuery(v)} />
      {groups.length === 0 && <Empty message={<Translation>No Operations match</Translation>} />}
      {groups.map((g) => (
        <div key={g.component || ''} className="op-picker-group">
          <div className="op-picker-title">
            <strong>{g.component || nameOf(props.on)}</strong>
            <span className="row-list-type">
              {g.component ? (
                g.type
              ) : (
                <Translation>{isPlaced(props.on) ? kinds[props.on.of] : 'The whole application'}</Translation>
              )}
            </span>
          </div>
          {g.choices.map((c) => (
            <OfferRow key={c.name} choice={c} onPick={() => props.onPick(c)} />
          ))}
        </div>
      ))}
    </div>
  );
};

// Where is the environment and the clusters a run is for. A cluster is chosen by name, or by a label where KubeVela shows
// any.
export const Where = (props: {
  choice: Choice;
  detail?: OfferDetail;
  check?: RunCheck;
  filled: Filled;
  onChange: (filled: Partial<Filled>) => void;
  // clustersOnly leaves out the environment, where there is none.
  clustersOnly?: boolean;
}) => {
  const { choice, detail, check, filled, onChange, clustersOnly } = props;
  const [labels, setLabels] = useState<string[]>([]);
  const known = detail?.clusters || [];
  const clusters = clustersShown(known, check);
  const chosen = ticked(filled, known, check);
  const offered = labelChoices(known);
  return (
    <div className="op-where">
      {!clustersOnly && (
        <>
          <label>
            <Translation>Environment</Translation>
          </label>
          <Select
            dataSource={choice.offers.map((o) => o.env)}
            value={filled.env}
            onChange={(v: string) => {
              setLabels([]);
              onChange({ env: v, clusters: undefined });
            }}
            aria-label="Environment"
          />
        </>
      )}
      {detail && (
        <label>
          <Translation>Clusters</Translation>
        </label>
      )}
      {detail?.runOnce && (
        <span>
          <Translation>Runs once, on the hub</Translation>
        </span>
      )}
      {detail && !detail.runOnce && (
        <div>
          <Checkbox.Group
            value={chosen}
            onChange={(v: any) => {
              setLabels([]);
              onChange({ clusters: v });
            }}
          >
            {clusters.map((c) => (
              <Checkbox key={c.name} value={c.name}>
                <span title={c.alias ? c.name : undefined}>{c.alias || c.name}</span>
                {c.disconnected && (
                  <span className="op-where-down">
                    <Translation>Disconnected</Translation>
                  </span>
                )}
              </Checkbox>
            ))}
          </Checkbox.Group>
          {clusters.length === 0 && (
            <span className="row-list-muted">
              <Translation>Not in any cluster yet</Translation>
            </span>
          )}
          {clusters.length > 0 && chosen.length === 0 && (
            <div className="op-where-none">
              <Translation>Pick at least one cluster.</Translation>
            </div>
          )}
        </div>
      )}
      {detail && !detail.runOnce && offered.length > 0 && (
        <>
          <label>
            <Translation>Pick by Label</Translation>
          </label>
          <Select
            mode="multiple"
            hasClear
            dataSource={offered.map((l) => ({ value: l, label: l }))}
            value={labels}
            onChange={(v: any) => {
              const picked: string[] = v || [];
              setLabels(picked);
              onChange({ clusters: picked.length ? clustersWith(known, picked) : undefined });
            }}
            locale={locale().Select}
            aria-label="Pick by Label"
          />
        </>
      )}
    </div>
  );
};

// Plan is what a run does, step by step, with the approval it waits for where it waits.
export const Plan = ({ detail }: { detail: OfferDetail }) => {
  const a = approvers(detail.approval);
  return (
    <>
      {detail.parallel && (
        <div className="op-help">
          <Translation>Steps start together unless they wait for another.</Translation>
        </div>
      )}
      <ol className={`op-plan${detail.parallel ? ' op-plan-together' : ''}`}>
        {planOf(detail.steps, detail.approval, detail.parallel).map((row) =>
          row.gate ? (
            <li key="gate" className="op-plan-gate">
              <Translation>{a?.perhaps ? 'May wait for approval by up to' : 'Waits for approval by'}</Translation>{' '}
              {a?.people} {people(a?.people || 1)} <Translation>other than you</Translation>
              {detail.approval?.expiresAfter && (
                <>
                  , <Translation>and is cancelled without it after</Translation> {howLong(detail.approval.expiresAfter)}
                </>
              )}
            </li>
          ) : (
            <li key={`${row.under || ''}/${row.step.name}`} className={row.under && 'op-plan-under'}>
              <span title={row.step.description}>{titleOf(row.step)}</span> <ImpactTag impact={row.step.impact} />
              {row.after.length > 0 && (
                <span className="op-plan-note">
                  <Translation>after</Translation> {row.after.join(', ')}
                </span>
              )}
              {row.step.parallel && (
                <span className="op-plan-note">
                  <Translation>its steps at the same time</Translation>
                </span>
              )}
              {row.step.loop && (
                <span className="op-plan-note">
                  <Translation>
                    {row.step.parallelPasses ? 'once for each item, all at once' : 'once for each item, one at a time'}
                  </Translation>
                </span>
              )}
              {row.step.if && (
                <span className="op-plan-note" title={row.step.if}>
                  <Translation>only when its condition holds</Translation>
                </span>
              )}
            </li>
          )
        )}
      </ol>
    </>
  );
};

// Lacks is why a run can't start where its account may not do what the steps need.
const Lacks = ({ lacks, setUp }: { lacks: NonNullable<RunCheck['lacks']>; setUp?: React.ReactNode }) => (
  <div className="op-notice tone-failed" role="alert">
    <strong>
      <Translation>This can&apos;t run here yet</Translation>
    </strong>
    <div>
      {lacks.runsAs ? (
        <>
          <Translation>It runs as</Translation> <code>{account(lacks.runsAs)}</code>,{' '}
          <Translation>which may not do this in</Translation> {lacks.namespace}:
        </>
      ) : (
        <Translation>The account it runs as may not do this:</Translation>
      )}
    </div>
    <ul>
      {lacks.access.map((l) => (
        <li key={l}>{l}</li>
      ))}
    </ul>
    {setUp}
  </div>
);

// Stops is why KubeVela would refuse the run. Parameters still to be filled in are left to the form to ask for. setUp is how
// to give the account what it lacks.
export const Stops = (props: { check?: RunCheck; incomplete: boolean; setUp?: React.ReactNode }) => {
  const { check, incomplete } = props;
  if (!check?.refused || (check.onlyParameters && incomplete)) {
    return null;
  }
  return check.lacks ? (
    <Lacks lacks={check.lacks} setUp={props.setUp} />
  ) : (
    <div className="op-notice tone-failed" role="alert">
      {sentence(check.refused)}
    </div>
  );
};

const operationName = /^[a-z0-9][a-z0-9.-]*$/;

// Waits is what comes before the first step: other runs, a delay, or somebody to start it.
export const Waits = (props: { on: On; env: string; offer: Offer; check?: RunCheck }) => {
  const { on, env, offer, check } = props;
  const of = isPlaced(on) ? { on, env } : { appName: on, env };
  const told = toldOf(check?.warnings, offer.approval);
  if (told.length === 0 && !offer.startDelay && !offer.startSuspended) {
    return null;
  }
  return (
    <div className="op-notice tone-suspended">
      {told.map((w) => {
        const ahead = aheadIn(w);
        return (
          <div key={w}>
            {ahead ? (
              <>
                <Translation>It will wait for</Translation>{' '}
                {ahead.map((name, i) => (
                  <React.Fragment key={name}>
                    {i > 0 && ', '}
                    {operationName.test(name) ? <Link to={operationLink(of, name)}>{name}</Link> : name}
                  </React.Fragment>
                ))}
                , <Translation>which has the same target.</Translation>
              </>
            ) : (
              `${sentence(w.replace(/^this Operation /, 'it '))}.`
            )}
          </div>
        );
      })}
      {offer.startSuspended && (
        <div>
          <Translation>Nothing runs until somebody starts it.</Translation>
        </div>
      )}
      {offer.startDelay && (
        <div>
          <Translation>It starts</Translation> {howLong(offer.startDelay)}{' '}
          <Translation>after its turn comes, so there is time to cancel.</Translation>
        </div>
      )}
    </div>
  );
};

// Leaves says that KubeVela doesn't undo what the steps do to the target while they run.
export const Leaves = ({ offer, component }: { offer: Offer; component?: string }) =>
  offer.suspendTargetReconciliation ? (
    <div className="op-notice tone-suspended">
      <Translation>Until it is over, KubeVela leaves</Translation>{' '}
      {component || <Translation>the whole application</Translation>} <Translation>as it is</Translation>.{' '}
      <Translation>What differs from the application is put back then.</Translation>
    </div>
  ) : null;

// Irreversible warns of the steps that can't be undone.
export const Irreversible = ({ detail }: { detail: OfferDetail }) => {
  if (detail.impact !== 'Irreversible') {
    return null;
  }
  const steps = irreversible(detail.steps);
  const { approval } = detail;
  const approved = approval && !approval.rules?.length && steps.length === 1 && steps[0].name === approval.before;
  return (
    <div className="op-notice tone-failed">
      <strong>{steps.map(titleOf).join(', ') || <Translation>This</Translation>}</strong>{' '}
      <Translation>can&apos;t be undone.</Translation>{' '}
      {approved && <Translation>It is only reached once approved.</Translation>}
    </div>
  );
};

// Advanced is how long the record of a run is kept.
export const Advanced = (props: { filled: Filled; onChange: (filled: Partial<Filled>) => void }) => {
  const [open, setOpen] = useState(false);
  const { filled, onChange } = props;
  return (
    <>
      <button type="button" className="op-advanced" onClick={() => setOpen(!open)} aria-expanded={open}>
        {open ? <AiOutlineDown /> : <AiOutlineRight />} <Translation>Advanced</Translation>
      </button>
      {open && (
        <div className="op-where">
          <label>
            <Translation>Keep the Record</Translation>
          </label>
          <Select
            dataSource={keeping.map((k) => ({ value: k.label, label: i18n.t(k.label) }))}
            value={filled.keep}
            onChange={(v: string) => onChange({ keep: v })}
            aria-label="Keep the Record"
          />
          <label>
            <Translation>Keep Failed Ones</Translation>
          </label>
          <Select
            dataSource={[
              { value: 'always', label: i18n.t('Always') },
              { value: 'same', label: i18n.t('Same as Above') },
            ]}
            value={filled.deleteFailed ? 'same' : 'always'}
            onChange={(v: string) => onChange({ deleteFailed: v === 'same' })}
            aria-label="Keep Failed Ones"
          />
        </div>
      )}
    </>
  );
};
