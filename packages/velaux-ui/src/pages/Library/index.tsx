import { Button, Input, Select } from '@alifd/next';
import { connect } from 'dva';
import { Link } from 'dva/router';
import React, { useCallback, useEffect, useState } from 'react';
import { AiOutlineSearch } from 'react-icons/ai';

import type { AppTemplate } from '../../api/appTemplate';
import { listAppTemplates } from '../../api/appTemplate';
import Empty from '../../components/Empty';
import { ListTitle } from '../../components/ListTitle';
import { Chip, ResourceCard, ResourceGrid } from '../../components/ResourceCard';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { allProjects } from '../../utils/currentProject';
import { locale } from '../../utils/locale';
import type { Failure } from '../../utils/polling';
import { failureOf } from '../../utils/polling';
import { categoriesOf, filterTemplates, templateLink, titleOf } from './library';
import { TemplateIcon, Unread } from './parts';
import './index.less';

type Props = { currentProject?: { current: string; resolved: boolean } };

// Library lists the Application templates the project may install.
const Library = (props: Props) => {
  const project = props.currentProject?.resolved ? props.currentProject.current : undefined;
  const [read, setRead] = useState<{ of?: string; list?: AppTemplate[]; failure?: Failure }>({});
  const [query, setQuery] = useState('');
  const [category, setCategory] = useState('');
  const load = useCallback(() => {
    if (!project) {
      return undefined;
    }
    let live = true;
    listAppTemplates(project).then(
      (res) => live && setRead({ of: project, list: res?.templates || [] }),
      (e) => live && setRead({ of: project, failure: failureOf(e) })
    );
    return () => {
      live = false;
    };
  }, [project]);
  useEffect(load, [load]);

  // What another project may install is never shown as this one's.
  const { list, failure } = read.of === project ? read : ({} as typeof read);
  const categories = categoriesOf(list || []);
  const within = categories.includes(category) ? category : '';
  const shown = filterTemplates(list || [], query, within);

  const body = () => {
    if (project === allProjects) {
      return <Empty message={<Translation>Pick a project to see what it can install</Translation>} />;
    }
    if (failure) {
      return <Unread failure={failure} onRetry={load} />;
    }
    if (!list) {
      return null;
    }
    if (shown.length === 0) {
      return (
        <Empty
          message={
            list.length === 0 ? (
              <Translation>There are no templates for this project yet</Translation>
            ) : (
              <Translation>No templates match</Translation>
            )
          }
        />
      );
    }
    return (
      <ResourceGrid>
        {shown.map((t) => (
          <ResourceCard
            key={t.name}
            icon={<TemplateIcon template={t} />}
            title={<Link to={templateLink(project || '', t.name)}>{titleOf(t)}</Link>}
            description={t.description}
            chips={t.category && <Chip>{t.category}</Chip>}
            footLeft={t.version}
            footRight={
              <Link to={templateLink(project || '', t.name)}>
                <Button type="primary" size="small" aria-label={`${i18n.t('Install')} ${titleOf(t)}`}>
                  <Translation>Install</Translation>
                </Button>
              </Link>
            }
          />
        ))}
      </ResourceGrid>
    );
  };
  return (
    <div className="library">
      <ListTitle title="Library" subTitle="Ready-made applications this project can install" />
      {!!list?.length && (
        <div className="library-toolbar">
          <Input
            innerBefore={<AiOutlineSearch className="library-search-icon" />}
            hasClear
            placeholder={i18n.t('Search templates').toString()}
            aria-label={i18n.t('Search templates').toString()}
            value={query}
            onChange={(v) => setQuery(v)}
            className="library-search"
          />
          {categories.length > 1 && (
            <Select
              value={within}
              dataSource={[
                { label: i18n.t('All Categories').toString(), value: '' },
                ...categories.map((c) => ({ label: c, value: c })),
              ]}
              onChange={(v: string) => setCategory(v || '')}
              locale={locale().Select}
              aria-label={i18n.t('Category').toString()}
              className="library-category"
            />
          )}
        </div>
      )}
      {body()}
    </div>
  );
};

export default connect((store: any) => ({ currentProject: store.currentProject }))(Library);
