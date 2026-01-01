import { Dialog } from '@alifd/next';
import React, { useState } from 'react';
import {
  AiOutlineDelete,
  AiOutlineDown,
  AiOutlineEdit,
  AiOutlinePauseCircle,
  AiOutlinePlayCircle,
  AiOutlineRight,
  AiOutlineThunderbolt,
} from 'react-icons/ai';

import Empty from '../../../../components/Empty';
import Permission from '../../../../components/Permission';
import { PropertyList } from '../../../../components/RowList';
import { RowAction } from '../../../../components/RowAction';
import { StatusBadge } from '../../../../components/StatusBadge';
import { Translation } from '../../../../components/Translation';
import type { ApplicationDetail, ApplicationTrigger } from '@velaux/data';
import { actionSummary, sourceSummary } from '../../../../utils/appTrigger';
import { locale } from '../../../../utils/locale';
import './index.less';

type Props = {
  triggers: ApplicationTrigger[];
  applicationDetail?: ApplicationDetail;
  onDelete: (name: string) => void;
  onEdit: (trigger: ApplicationTrigger) => void;
  // onSuspend suspends a trigger, or resumes it when suspend is false.
  onSuspend: (trigger: ApplicationTrigger, suspend: boolean) => void;
};

// AppTriggerList lists the Application's spec.triggers as rows: what fires
// each one and what it does, and whether it is suspended. A row expands to its
// source's properties, filter and timing. How each one ran is on the status page.
const AppTriggerList = ({ triggers, applicationDetail, onDelete, onEdit, onSuspend }: Props) => {
  const [open, setOpen] = useState<Record<string, boolean>>({});
  const projectName = applicationDetail?.project?.name;
  const toggle = (name: string) => setOpen({ ...open, [name]: !open[name] });
  const confirmDelete = (name: string) => {
    Dialog.alert({
      content: 'Are you sure want to delete this trigger?',
      onOk: () => onDelete(name),
      locale: locale().Dialog,
    });
  };
  if (triggers.length === 0) {
    return <Empty message={<Translation>There are no triggers</Translation>} />;
  }
  const resource = (name: string) => `project:${projectName}/application:${applicationDetail?.name}/appTrigger:${name}`;
  return (
    <div className="row-list app-trigger-list">
      <div className="row-list-head">
        <span />
        <span>
          <Translation>Name</Translation>
        </span>
        <span>
          <Translation>When</Translation>
        </span>
        <span>
          <Translation>Does</Translation>
        </span>
        <span />
      </div>
      {triggers.map((t) => {
        const expanded = !!open[t.name];
        return (
          <div key={t.name} className={`row-list-row ${expanded ? 'expanded' : ''}`}>
            <div className="row-list-main">
              <span className="row-list-chevron" onClick={() => toggle(t.name)}>
                {expanded ? <AiOutlineDown /> : <AiOutlineRight />}
              </span>
              <span className="row-list-name" onClick={() => toggle(t.name)}>
                <AiOutlineThunderbolt className="row-list-icon" />
                <span>
                  <span className="row-list-title">{t.name}</span>
                  <span className="row-list-type">{t.source.type}</span>
                  {t.suspend && <StatusBadge tone="suspended" label="Suspended" />}
                </span>
              </span>
              <span className="app-trigger-when">
                {sourceSummary(t)}
                {t.filter && (
                  <span className="row-list-muted">
                    {' '}
                    <Translation>if</Translation> <code className="row-list-code">{t.filter}</code>
                  </span>
                )}
              </span>
              <span>
                <code className="row-list-code">{actionSummary(t)}</code>
              </span>
              <span className="row-list-actions">
                {!applicationDetail?.readOnly && (
                  <Permission request={{ resource: resource(t.name), action: 'update' }} project={projectName}>
                    <RowAction
                      icon={t.suspend ? <AiOutlinePlayCircle /> : <AiOutlinePauseCircle />}
                      label={t.suspend ? 'Resume' : 'Suspend'}
                      onClick={() => onSuspend(t, !t.suspend)}
                    />
                  </Permission>
                )}
                {!applicationDetail?.readOnly && (
                  <RowAction icon={<AiOutlineEdit />} label="Edit" onClick={() => onEdit(t)} />
                )}
                {!applicationDetail?.readOnly && (
                  <Permission request={{ resource: resource(t.name), action: 'delete' }} project={projectName}>
                    <RowAction icon={<AiOutlineDelete />} label="Delete" danger onClick={() => confirmDelete(t.name)} />
                  </Permission>
                )}
              </span>
            </div>
            {expanded && (
              <div className="row-list-detail">
                <div className="row-list-detail-title">
                  <Translation>Source</Translation>
                </div>
                <PropertyList properties={t.source.properties || {}} />
                {(t.debounce || t.cooldown || t.concurrency) && (
                  <>
                    <div className="row-list-detail-title app-trigger-timing">
                      <Translation>Timing</Translation>
                    </div>
                    <PropertyList
                      properties={{
                        ...(t.debounce ? { debounce: t.debounce } : {}),
                        ...(t.cooldown ? { cooldown: t.cooldown } : {}),
                        ...(t.concurrency ? { concurrency: t.concurrency } : {}),
                      }}
                    />
                  </>
                )}
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
};

export default AppTriggerList;
