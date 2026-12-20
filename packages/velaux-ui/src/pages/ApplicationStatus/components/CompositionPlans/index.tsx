import { Button, Dialog, Message } from '@alifd/next';
import React, { useEffect, useState } from 'react';

import { approveCompositionPlan, listCompositionPlans } from '../../../../api/application';
import Permission from '../../../../components/Permission';
import { Translation } from '../../../../components/Translation';
import i18n from '../../../../i18n';
import type { ApplicationStatus, HeldCompositionPlan } from '@velaux/data';
import { planSign } from '../../../../utils/compositions';
import { handleError } from '../../../../utils/errors';
import { locale } from '../../../../utils/locale';
import './index.less';

type Props = {
  appName: string;
  envName: string;
  projectName?: string;
  status: ApplicationStatus;
  onChanged: () => void;
  readOnly?: boolean;
};

// planHeld is whether the controller holds a pinned composition component
// on a plan nobody has approved.
export const planHeld = (status?: ApplicationStatus) =>
  !!status?.conditions?.find((c) => c.type === 'CompositionPlanChanged' && c.status === 'True');

// PlanView is one held plan: what it would change, and what is known only
// once it applies.
const PlanView = (props: { plan: HeldCompositionPlan }) => (
  <div className="composition-plan-body">
    {props.plan.changes.map((c) => (
      <div key={`${c.path}@${c.cluster || ''}`} className={`composition-plan-change action-${c.action}`}>
        <div className="composition-plan-line">
          <span className="composition-plan-sign">{planSign(c.action)}</span>
          <span className="composition-plan-path">{c.path}</span>
          <span className="composition-plan-type">{c.type}</span>
          {c.fields && c.fields.length > 0 && <span className="composition-plan-fields">{c.fields.join(', ')}</span>}
        </div>
        {(c.calls || []).map((call, i) => (
          <div key={i} className="composition-plan-call">
            <code>
              {call.method} {call.url}
            </code>
          </div>
        ))}
      </div>
    ))}
    {(props.plan.waiting || []).map((w) => (
      <div key={w} className="composition-plan-waiting">
        <span className="composition-plan-sign">?</span>
        {w}
      </div>
    ))}
  </div>
);

// CompositionPlans lists the plans held in this environment, each approved
// on its own: approving pins the component on that cluster to the plan
// shown, so it applies exactly that.
const CompositionPlans = (props: Props) => {
  const [plans, setPlans] = useState<HeldCompositionPlan[]>([]);
  const [confirm, setConfirm] = useState<HeldCompositionPlan>();
  const held = planHeld(props.status);
  const { appName, envName } = props;

  useEffect(() => {
    if (!held) {
      setPlans([]);
      return;
    }
    listCompositionPlans({ appName, envName }).then((res: { plans?: HeldCompositionPlan[] }) =>
      setPlans(res?.plans || [])
    );
  }, [held, appName, envName, props.status]);

  if (!held || plans.length === 0) {
    return null;
  }
  const resource = `project:${props.projectName}/application:${appName}/envBinding:${envName}`;
  const approve = (plan: HeldCompositionPlan) => {
    approveCompositionPlan({
      appName,
      envName,
      component: plan.component,
      cluster: plan.cluster,
      planned: plan.planned,
    })
      .then(() => {
        Message.success(i18n.t('Plan approved: the component applies it on its next reconcile').toString());
        setConfirm(undefined);
        props.onChanged();
      })
      .catch((err) => {
        setConfirm(undefined);
        handleError(err);
      });
  };
  return (
    <section className="status-section">
      <div className="status-section-title">
        <Translation>Changes waiting for approval</Translation>
      </div>
      <div className="composition-plans">
        <p className="composition-plans-hint">
          <Translation>
            These components are pinned to an approved plan, and what they would change now is not it. Nothing is sent
            until the plan is approved.
          </Translation>
        </p>
        {plans.map((plan) => (
          <div key={`${plan.component}@${plan.cluster}`} className="composition-plan">
            <div className="composition-plan-header">
              <div>
                <span className="composition-plan-component">{plan.component}</span>
                <span className="composition-plan-cluster">{plan.cluster}</span>
                <span className="composition-plan-hash" title={i18n.t('Plan hash').toString()}>
                  {plan.planned}
                </span>
              </div>
              {!props.readOnly && (
                <Permission request={{ resource, action: 'update' }} project={props.projectName}>
                  <Button type="primary" size="small" onClick={() => setConfirm(plan)}>
                    <Translation>Approve</Translation>
                  </Button>
                </Permission>
              )}
            </div>
            <PlanView plan={plan} />
          </div>
        ))}
      </div>
      {confirm && (
        <Dialog
          visible
          v2
          title={i18n.t('Approve this plan?').toString()}
          onClose={() => setConfirm(undefined)}
          onCancel={() => setConfirm(undefined)}
          footer={
            <div>
              <Button type="primary" onClick={() => approve(confirm)}>
                <Translation>Approve</Translation>
              </Button>
              <Button style={{ marginLeft: 8 }} onClick={() => setConfirm(undefined)}>
                <Translation>Cancel</Translation>
              </Button>
            </div>
          }
          locale={locale().Dialog}
        >
          <p className="composition-plans-hint">
            {i18n.t('{{component}} on {{cluster}} applies these changes, and only these.', {
              component: confirm.component,
              cluster: confirm.cluster,
            })}
          </p>
          <PlanView plan={confirm} />
        </Dialog>
      )}
    </section>
  );
};

export default CompositionPlans;
