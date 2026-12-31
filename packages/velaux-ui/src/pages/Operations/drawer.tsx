import { Button, Loading } from '@alifd/next';
import React, { useEffect, useMemo, useRef, useState } from 'react';
import { flushSync } from 'react-dom';

import { checkRun, getOffer, runOperation } from '../../api/operation';
import DrawerWithFooter from '../../components/Drawer';
import { Translation } from '../../components/Translation';
import UISchema from '../../components/UISchema';
import { locationService } from '../../services/LocationService';
import { latestByKey } from '../../utils/latest';
import type { Failure } from '../../utils/polling';
import { failureOf } from '../../utils/polling';
import { SetUpAccess } from './access';
import { operationLink } from './model';
import type { Choice, Filled } from './offers';
import { defaultsOf, keeping, mayRun, requestOf, unfilled, unsaid } from './offers';
import { Advanced, Irreversible, Leaves, Picker, Plan, Stops, Waits, Where } from './run';
import { Refused, Unread } from './state';
import type { ListedOffers, OfferDetail, RunCheck } from './types';

// checkAfter is how long the form rests before KubeVela is asked about what is in it.
const checkAfter = 400;

// useDetail is what the choice takes in env.
function useDetail(appName: string, choice: Choice, env: string) {
  const offer = choice.offers.find((o) => o.env === env) || choice.offers[0];
  const [read, setRead] = useState<{ of?: string; detail?: OfferDetail; failure?: Failure }>({});
  const [tries, setTries] = useState(0);
  useEffect(() => {
    let live = true;
    getOffer(appName, offer.env, offer.id, choice.component).then(
      (detail) => live && setRead({ of: offer.env, detail }),
      (e) => live && setRead({ of: offer.env, failure: failureOf(e) })
    );
    return () => {
      live = false;
    };
  }, [appName, offer.env, offer.id, choice.component, tries]);
  const retry = () => {
    setRead({});
    setTries(tries + 1);
  };
  return { offer, retry, ...(read.of === offer.env ? { detail: read.detail, failure: read.failure } : {}) };
}

// RunDrawer asks for what one Operation takes, and runs it.
const RunDrawer = (props: { appName: string; choice: Choice; onClose: () => void }) => {
  const { appName, choice, onClose } = props;
  const [filled, setFilled] = useState<Filled>({
    env: choice.offers[0].env,
    parameters: {},
    keep: keeping[0].label,
    deleteFailed: false,
  });
  const change = (c: Partial<Filled>) => setFilled((f) => ({ ...f, ...c }));
  const { offer, detail, failure, retry } = useDetail(appName, choice, filled.env);
  const [checked, setChecked] = useState<{ for?: string; check?: RunCheck }>({});
  const [refused, setRefused] = useState<Failure>();
  const [running, setRunning] = useState(false);
  const [submitted, setSubmitted] = useState(false);
  const form = useRef<UISchema>(null);
  const top = useRef<HTMLDivElement>(null);
  const [again, setAgain] = useState(0);
  const latest = useMemo(() => latestByKey<RunCheck | undefined>(), []);

  useEffect(() => {
    if (detail) {
      setFilled((f) => ({ ...f, parameters: { ...defaultsOf(detail.uiSchema), ...f.parameters } }));
    }
  }, [detail]);

  // Only an answer about the same environment says anything of this one.
  const check = checked.for === filled.env ? checked.check : undefined;
  const none = filled.clusters?.length === 0;
  const asked = JSON.stringify(requestOf(choice, filled));
  useEffect(() => {
    if (!detail || none) {
      return undefined;
    }
    const request = JSON.parse(asked);
    const timer = setTimeout(() => {
      // Where KubeVela can't be asked first, running it says what is wrong.
      const answer = checkRun(appName, request).catch(() => undefined);
      latest('check', answer, (c) => setChecked({ for: request.env, check: c }));
    }, checkAfter);
    return () => clearTimeout(timer);
  }, [appName, asked, detail, none, latest, again]);

  const incomplete = unfilled(detail?.uiSchema, filled.parameters);
  const send = async () => {
    setRunning(true);
    setRefused(undefined);
    try {
      const op = await runOperation(appName, {
        ...requestOf(choice, filled),
        // It runs where the form shows it will, unless KubeVela has yet to say where that is.
        clusters: filled.clusters || check?.clusters,
      });
      locationService.push(operationLink({ appName, env: filled.env }, op.metadata.name));
    } catch (e) {
      setRunning(false);
      setRefused(failureOf(e));
      top.current?.scrollIntoView();
    }
  };
  const run = () => {
    if (!form.current) {
      send();
      return;
    }
    // The form shows every error only once somebody has tried to run it.
    flushSync(() => setSubmitted(true));
    form.current.validate((error?: string) => !error && send());
  };
  const target = choice.component || appName;
  return (
    <DrawerWithFooter
      title={
        <span>
          <Translation>Run</Translation> {choice.name} <Translation>on</Translation> {target}
        </span>
      }
      width={720}
      onClose={onClose}
      extButtons={
        <>
          <Button onClick={onClose} style={{ marginRight: 8 }}>
            <Translation>Cancel</Translation>
          </Button>
          <Button
            type="primary"
            warning={offer.impact === 'Irreversible'}
            loading={running}
            disabled={running || !detail || !mayRun(filled, check)}
            onClick={run}
            data-action="run"
          >
            <Translation>Run</Translation>
          </Button>
        </>
      }
    >
      <div className="op-run" ref={top}>
        <Refused failure={unsaid(refused, check)} />
        {offer.description && <p className="op-run-description">{offer.description}</p>}
        <Stops
          check={check}
          incomplete={incomplete}
          setUp={
            detail?.account && (
              <SetUpAccess
                key={detail.env}
                appName={appName}
                offer={detail}
                component={choice.component}
                onReady={() => setAgain((n) => n + 1)}
              />
            )
          }
        />
        <section>
          <h4>
            <Translation>Where</Translation>
          </h4>
          <Where choice={choice} detail={detail} check={check} filled={filled} onChange={change} />
        </section>
        {failure && <Unread failure={failure} onRetry={retry} />}
        {!detail && !failure && <Loading visible className="op-loading" />}
        {detail && (
          <>
            {detail.uiSchema && detail.uiSchema.length > 0 && (
              <section>
                <h4>
                  <Translation>Parameters</Translation>
                </h4>
                <UISchema
                  key={detail.env}
                  ref={form}
                  mode="new"
                  submitted={submitted}
                  uiSchema={detail.uiSchema}
                  definition={{ type: 'operation', name: detail.name, description: detail.description || '' }}
                  value={{ ...defaultsOf(detail.uiSchema), ...filled.parameters }}
                  onChange={(v: any) => change({ parameters: v || {} })}
                />
              </section>
            )}
            {detail.steps.length > 0 && (
              <section>
                <h4>
                  <Translation>What It Does</Translation>
                </h4>
                <Plan detail={detail} />
              </section>
            )}
            {(!check?.refused || check.onlyParameters) && (
              <Waits appName={appName} env={filled.env} offer={detail} check={check} />
            )}
            <Leaves offer={detail} component={choice.component} />
            <Irreversible detail={detail} />
            <Advanced filled={filled} onChange={change} />
          </>
        )}
      </div>
    </DrawerWithFooter>
  );
};

// RunOperation is the drawer an Operation is run from, opening on the picker unless one is picked already.
export const RunOperation = (props: {
  appName: string;
  listed: ListedOffers;
  picked?: Choice;
  onClose: () => void;
}) => {
  const [choice, setChoice] = useState(props.picked);
  if (choice) {
    return <RunDrawer appName={props.appName} choice={choice} onClose={props.onClose} />;
  }
  return (
    <DrawerWithFooter title={<Translation>Run Operation</Translation>} width={720} onClose={props.onClose}>
      <Picker appName={props.appName} listed={props.listed} onPick={setChoice} />
    </DrawerWithFooter>
  );
};
