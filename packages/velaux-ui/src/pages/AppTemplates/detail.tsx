import type { LoginUserInfo } from '@velaux/data';
import { Button, Message } from '@alifd/next';
import { connect } from 'dva';
import { Link } from 'dva/router';
import React, { useCallback, useEffect, useState } from 'react';
import { AiOutlineDown, AiOutlineRight } from 'react-icons/ai';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';

import type { PublishedTemplateDetail, TemplateAccess, TemplateRelease } from '../../api/appTemplate';
import { getPublishedTemplate } from '../../api/appTemplate';
import { PageHeader } from '../../components/PageHeader';
import { RelativeTime } from '../../components/RelativeTime';
import { Chip } from '../../components/ResourceCard';
import '../../components/RowList';
import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { checkPermission } from '../../utils/permission';
import type { Failure } from '../../utils/polling';
import { failureOf } from '../../utils/polling';
import { aboutOf, sentence, titleOf } from '../Library/library';
import { Unread } from '../Library/parts';
import '../Library/index.less';
import { GrantDialog } from './grant';
import { Definitions, TemplateState } from './parts';
import { accessLink, registryLink, templatesPath, ungranted } from './templates';
import './index.less';

type Props = { match: { params: { name: string } }; userInfo?: LoginUserInfo };

const Access = (props: { access: TemplateAccess }) => {
  const { access } = props;
  if (access.everyone) {
    return <Translation>Every project on this hub can install it.</Translation>;
  }
  if (ungranted(access)) {
    return <Translation>Nobody can install this template until it is granted.</Translation>;
  }
  return (
    <div className="app-templates-access">
      {access.tenants.length > 0 && (
        <div>
          <span className="row-list-muted">
            <Translation>Tenants</Translation>
          </span>
          {access.tenants.map((t) => (
            <Link key={t.name} to={accessLink(t.name)}>
              {t.alias || t.name}
            </Link>
          ))}
        </div>
      )}
      {access.projects.length > 0 && (
        <div>
          <span className="row-list-muted">
            <Translation>Projects</Translation>
          </span>
          {access.projects.map((p) => (
            <span key={p.name}>{p.alias || p.name}</span>
          ))}
        </div>
      )}
    </div>
  );
};

const Release = (props: { release: TemplateRelease; counted: boolean }) => {
  const { release } = props;
  const [open, setOpen] = useState(false);
  return (
    <div className={`row-list-row ${open ? 'expanded' : ''}`}>
      <div className="row-list-main">
        <button
          type="button"
          className="app-templates-expand"
          aria-expanded={open}
          onClick={() => setOpen(!open)}
          title={i18n.t('Definitions It Uses').toString()}
        >
          {open ? <AiOutlineDown /> : <AiOutlineRight />}
          <span className="row-list-title">{release.version}</span>
        </button>
        <span>
          <RelativeTime time={release.published} />
        </span>
        {props.counted && <span>{release.installs}</span>}
      </div>
      {open && (
        <div className="row-list-detail">
          <div className="row-list-detail-title">
            <Translation>Definitions It Uses</Translation>
          </div>
          <Definitions definitions={release.definitions || []} />
        </div>
      )}
    </div>
  );
};

// AppTemplateDetail is a template on the hub: who may install it, its versions and the applications made from it.
const AppTemplateDetail = (props: Props) => {
  const { name } = props.match.params;
  const [read, setRead] = useState<{ of?: string; detail?: PublishedTemplateDetail; failure?: Failure }>({});
  const [granting, setGranting] = useState(false);
  const load = useCallback(() => {
    let live = true;
    getPublishedTemplate(name).then(
      (detail) => live && setRead({ of: name, detail }),
      (e) => live && setRead({ of: name, failure: failureOf(e) })
    );
    return () => {
      live = false;
    };
  }, [name]);
  useEffect(load, [load]);
  const { detail, failure } = read.of === name ? read : ({} as typeof read);
  if (failure) {
    return <Unread failure={failure} onRetry={load} />;
  }
  if (!detail) {
    return null;
  }
  const canPublish = checkPermission({ resource: 'appTemplate:*', action: 'create' }, '', props.userInfo);
  const about = aboutOf(detail.readme);
  const made = detail.made || [];
  const newest = detail.releases?.find((r) => r.version === detail.version);
  const counted = !!detail.installs;
  return (
    <div className="app-templates">
      <PageHeader
        breadcrumb={[{ to: templatesPath, title: 'Templates' }, { title: titleOf(detail) }]}
        title={titleOf(detail)}
        description={detail.description}
        actions={
          canPublish && (
            <Link to={registryLink()}>
              <Button>
                <Translation>Publish Another Version</Translation>
              </Button>
            </Link>
          )
        }
      >
        {detail.version && <span className="row-list-muted">{detail.version}</span>}
        {detail.category && <Chip>{detail.category}</Chip>}
        <TemplateState template={detail} />
      </PageHeader>
      {detail.problem && (
        <div className="library-refused" role="alert">
          <strong>
            <Translation>The version last sent to this hub is not published</Translation>
          </strong>
          <div>{sentence(detail.problem)}</div>
        </div>
      )}
      {detail.changed && (
        <div className="app-templates-changed" role="status">
          <strong>
            {i18n.t('Definitions have changed on this hub since {{version}} was published', { version: detail.version }).toString()}
          </strong>
          <div>
            <Translation>
              New installs use them as they are now. Existing applications do from their next change. Test the template, then publish a new version.
            </Translation>
          </div>
          <Definitions definitions={(newest?.definitions || []).filter((d) => d.changed)} />
        </div>
      )}
      {detail.access && !(ungranted(detail.access) && !detail.version) && (
        <section className="library-panel" data-section="access">
          <h2>
            <Translation>Who May Install</Translation>
            {!detail.access.everyone && (
              <Button type={ungranted(detail.access) ? 'primary' : 'normal'} size="small" onClick={() => setGranting(true)}>
                <Translation>Grant</Translation>
              </Button>
            )}
          </h2>
          <Access access={detail.access} />
        </section>
      )}
      {detail.releases?.length > 0 && (
        <section className="library-panel" data-section="versions">
          <h2>
            <Translation>Versions</Translation>
          </h2>
          <div className={`row-list app-templates-releases ${counted ? '' : 'uncounted'}`}>
            <div className="row-list-head">
              <span>
                <Translation>Version</Translation>
              </span>
              <span>
                <Translation>Published</Translation>
              </span>
              {counted && (
                <span>
                  <Translation>Installed</Translation>
                </span>
              )}
            </div>
            {detail.releases.map((r) => (
              <Release key={r.version} release={r} counted={counted} />
            ))}
          </div>
        </section>
      )}
      {counted && (
        <section className="library-panel" data-section="made">
          <h2>
            <Translation>Applications</Translation>
          </h2>
          {made.length === 0 ? (
            <Translation>Nothing is made from this template yet.</Translation>
          ) : (
            <div className="row-list app-templates-made">
              <div className="row-list-head">
                <span>
                  <Translation>Name</Translation>
                </span>
                <span>
                  <Translation>Project</Translation>
                </span>
                <span>
                  <Translation>Version</Translation>
                </span>
              </div>
              {made.map((a) => (
                <div key={`${a.namespace}/${a.name}`} className="row-list-row">
                  <div className="row-list-main">
                    <span>
                      <span className="row-list-title">{a.name}</span> <span className="row-list-muted">{a.namespace}</span>
                    </span>
                    <span>{a.project}</span>
                    <span className="app-templates-version">
                      {a.version}
                      {a.behind && <StatusBadge tone="progressing" label="Update Available" />}
                    </span>
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>
      )}
      {about && (
        <section className="library-panel">
          <h2>
            <Translation>About</Translation>
          </h2>
          <ReactMarkdown className="markdown-body" remarkPlugins={[remarkGfm]}>
            {about}
          </ReactMarkdown>
        </section>
      )}
      {granting && detail.access && (
        <GrantDialog
          title={titleOf(detail)}
          access={detail.access}
          onClose={() => setGranting(false)}
          onGranted={() => {
            setGranting(false);
            Message.success(i18n.t('Granted').toString());
            load();
          }}
        />
      )}
    </div>
  );
};

export default connect((store: any) => ({ userInfo: store.user?.userInfo }))(AppTemplateDetail);
