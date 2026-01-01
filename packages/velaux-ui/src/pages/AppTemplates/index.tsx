import type { LoginUserInfo } from '@velaux/data';
import { Button, Input, Select } from '@alifd/next';
import { connect } from 'dva';
import { Link, routerRedux } from 'dva/router';
import React, { useCallback, useEffect, useState } from 'react';
import { AiOutlineSearch } from 'react-icons/ai';

import type { PublishedTemplate, RegistryTemplate } from '../../api/appTemplate';
import { listPublishedTemplates, listRegistryTemplates, listTemplateRegistries } from '../../api/appTemplate';
import Empty from '../../components/Empty';
import { ListTitle } from '../../components/ListTitle';
import { PageTab, PageTabs } from '../../components/PageTabs';
import '../../components/RowList';
import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { locale } from '../../utils/locale';
import { checkPermission } from '../../utils/permission';
import type { Failure } from '../../utils/polling';
import { failureOf } from '../../utils/polling';
import { titleOf } from '../Library/library';
import { TemplateIcon, Unread } from '../Library/parts';
import '../Library/index.less';
import { installsOf, TemplateState } from './parts';
import { publishedMessage } from './published';
import { PublishDialog } from './publish';
import {
  newestOnHub,
  publishedLink,
  registryLink,
  searchTemplates,
  standingOf,
  templatesPath,
  ungranted,
  whoMayInstall,
} from './templates';
import './index.less';

type Props = { location: { search: string }; dispatch: (action: any) => void; userInfo?: LoginUserInfo };

const Search = (props: { value: string; onChange: (v: string) => void; children?: React.ReactNode }) => (
  <div className="library-toolbar">
    {props.children}
    <Input
      innerBefore={<AiOutlineSearch className="library-search-icon" />}
      hasClear
      placeholder={i18n.t('Search templates').toString()}
      aria-label={i18n.t('Search templates').toString()}
      value={props.value}
      onChange={(v) => props.onChange(v)}
      className="library-search"
    />
  </div>
);

const Head = (props: { labels: string[] }) => (
  <div className="row-list-head">
    {props.labels.map((l, i) => (
      <span key={l || i}>{l && <Translation>{l}</Translation>}</span>
    ))}
  </div>
);

// WhoMayInstall names the first few a template is granted to.
const WhoMayInstall = (props: { template: PublishedTemplate }) => {
  const { access } = props.template;
  if (!access) {
    return null;
  }
  if (access.everyone) {
    return <Translation>Everyone</Translation>;
  }
  if (ungranted(access)) {
    return <StatusBadge tone="neutral" label="Nobody Yet" />;
  }
  const names = whoMayInstall(access);
  return (
    <span title={names.join(', ')}>
      {names.slice(0, 2).join(', ')}
      {names.length > 2 && ` +${names.length - 2}`}
    </span>
  );
};

const OnThisHub = (props: { canPublish: boolean }) => {
  const [read, setRead] = useState<{ list?: PublishedTemplate[]; failure?: Failure }>({});
  const [query, setQuery] = useState('');
  const load = useCallback(() => {
    listPublishedTemplates().then(
      (res) => setRead({ list: res?.templates || [] }),
      (e) => setRead({ failure: failureOf(e) })
    );
  }, []);
  useEffect(load, [load]);
  const { list, failure } = read;
  if (failure) {
    return <Unread failure={failure} onRetry={load} />;
  }
  if (!list) {
    return null;
  }
  if (list.length === 0) {
    return (
      <Empty
        message={
          <div className="library-unread">
            <Translation>There are no templates on this hub yet</Translation>
            {props.canPublish && (
              <Link to={registryLink()}>
                <Button type="primary">
                  <Translation>Publish from a Registry</Translation>
                </Button>
              </Link>
            )}
          </div>
        }
      />
    );
  }
  const shown = searchTemplates(list, query);
  const tenants = list.some((t) => t.access);
  const installs = list.some((t) => t.installs);
  return (
    <>
      <Search value={query} onChange={setQuery} />
      {shown.length === 0 ? (
        <Empty message={<Translation>No templates match</Translation>} />
      ) : (
        <div className={`row-list app-templates-hub ${tenants ? '' : 'untenanted'} ${installs ? '' : 'uncounted'}`}>
          <Head labels={['Name', 'Version', ...(installs ? ['Installed'] : []), ...(tenants ? ['Who May Install'] : [])]} />
          {shown.map((t) => (
            <div key={t.name} className="row-list-row">
              <div className="row-list-main">
                <Link className="row-list-name" to={publishedLink(t.name)}>
                  <span className="app-templates-icon">
                    <TemplateIcon template={t} />
                  </span>
                  <span>
                    <span className="row-list-title">{titleOf(t)}</span>
                    {t.description && <span className="row-list-type">{t.description}</span>}
                  </span>
                </Link>
                <span className="app-templates-version">
                  {t.version}
                  <TemplateState template={t} />
                </span>
                {installs && <span>{t.installs && installsOf(t.installs)}</span>}
                {tenants && (
                  <span>
                    <WhoMayInstall template={t} />
                  </span>
                )}
              </div>
            </div>
          ))}
        </div>
      )}
    </>
  );
};

const FromARegistry = (props: { registry: string; go: (to: string, replace?: boolean) => void }) => {
  const { registry, go } = props;
  const [names, setNames] = useState<{ list?: string[]; failure?: Failure }>({});
  const [read, setRead] = useState<{ of?: string; list?: RegistryTemplate[]; failure?: Failure }>({});
  const [query, setQuery] = useState('');
  const [publishing, setPublishing] = useState<RegistryTemplate>();
  const loadNames = useCallback(() => {
    listTemplateRegistries().then(
      (res) => setNames({ list: res?.registries || [] }),
      (e) => setNames({ failure: failureOf(e) })
    );
  }, []);
  useEffect(loadNames, [loadNames]);
  const at = registry || names.list?.[0] || '';
  const load = useCallback(() => {
    if (!at) {
      return undefined;
    }
    let live = true;
    listRegistryTemplates(at).then(
      (res) => live && setRead({ of: at, list: res?.templates || [] }),
      (e) => live && setRead({ of: at, failure: failureOf(e) })
    );
    return () => {
      live = false;
    };
  }, [at]);
  useEffect(load, [load]);

  if (names.failure) {
    return <Unread failure={names.failure} onRetry={loadNames} />;
  }
  if (!names.list) {
    return null;
  }
  if (names.list.length === 0) {
    return (
      <Empty message={<Translation>There are no registries yet. Add one on the Addons page.</Translation>} />
    );
  }
  const { list, failure } = read.of === at ? read : ({} as typeof read);
  const shown = searchTemplates(list || [], query);
  return (
    <>
      <Search value={query} onChange={setQuery}>
        <Select
          value={at}
          dataSource={names.list.map((n) => ({ label: n, value: n }))}
          onChange={(v: string) => go(registryLink(v), true)}
          locale={locale().Select}
          aria-label={i18n.t('Registry').toString()}
          className="library-category"
        />
      </Search>
      {failure ? (
        <Unread failure={failure} onRetry={load} />
      ) : !list ? null : shown.length === 0 ? (
        <Empty
          message={
            <Translation>{list.length ? 'No templates match' : 'There are no templates in this registry'}</Translation>
          }
        />
      ) : (
        <div className="row-list app-templates-registry">
          <Head labels={['Name', 'Newest', 'On This Hub', '']} />
          {shown.map((t) => {
            const standing = standingOf(t);
            return (
              <div key={t.name} className="row-list-row">
                <div className="row-list-main">
                  <span className="row-list-title">{t.name}</span>
                  <span>{t.newest}</span>
                  <span className="app-templates-version">
                    {standing === 'unpublished' ? (
                      <span className="row-list-muted">
                        <Translation>Not Published</Translation>
                      </span>
                    ) : (
                      <Link to={publishedLink(t.name)}>{newestOnHub(t)}</Link>
                    )}
                    {standing === 'newer' && <StatusBadge tone="progressing" label="Newer Available" />}
                  </span>
                  <span className="row-list-actions">
                    <Button
                      size="small"
                      type={standing === 'published' ? 'normal' : 'primary'}
                      onClick={() => setPublishing(t)}
                      aria-label={`${i18n.t('Publish')} ${t.name}`}
                    >
                      <Translation>Publish</Translation>
                    </Button>
                  </span>
                </div>
              </div>
            );
          })}
        </div>
      )}
      {publishing && (
        <PublishDialog
          registry={at}
          template={publishing}
          onClose={() => setPublishing(undefined)}
          onPublished={(made) => {
            publishedMessage(made);
            go(publishedLink(publishing.name));
          }}
        />
      )}
    </>
  );
};

// AppTemplates is the Platform's side of the Library: what is on the hub, who may install it, and publishing more.
const AppTemplates = (props: Props) => {
  const canPublish = checkPermission({ resource: 'appTemplate:*', action: 'create' }, '', props.userInfo);
  const from = new URLSearchParams(props.location.search).get('from');
  const registry = canPublish && from !== null;
  return (
    <div className="app-templates">
      <ListTitle title="Templates" subTitle="Ready-made applications on this hub, and who may install them" />
      {canPublish && (
        <PageTabs>
          <PageTab label="On This Hub" to={templatesPath} active={!registry} />
          <PageTab label="From a Registry" to={registryLink()} active={registry} />
        </PageTabs>
      )}
      {registry ? (
        <FromARegistry
          registry={from || ''}
          go={(to, replace) => props.dispatch(replace ? routerRedux.replace(to) : routerRedux.push(to))}
        />
      ) : (
        <OnThisHub canPublish={canPublish} />
      )}
    </div>
  );
};

export default connect((store: any) => ({ userInfo: store.user?.userInfo }))(AppTemplates);
