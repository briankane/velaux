import { Select } from '@alifd/next';
import { connect } from 'dva';
import React, { useEffect, useMemo, useState } from 'react';
import { AiOutlineProject } from 'react-icons/ai';

import type { LoginUserInfo } from '@velaux/data';
import { getProjectList } from '../../api/project';
import i18n from '../../i18n';
import { locale } from '../../utils/locale';
import { allProjects, askedProject, projectsToPick, resolveProject, seesAllProjects } from '../../utils/currentProject';
import './index.less';

type Props = {
  userInfo?: LoginUserInfo;
  current: string;
  resolved: boolean;
  dispatch: (action: any) => void;
};

// ProjectPicker sets the project every view is scoped to, from those the user may open.
const ProjectPickerView = (props: Props) => {
  const { userInfo, current, resolved, dispatch } = props;
  const own = userInfo?.projects;
  const all = seesAllProjects(userInfo);
  // Every project, for those who may see them all: undefined until it is read, and empty where it can't be.
  const [every, setEvery] = useState<Array<{ name: string; alias?: string }> | undefined>();
  const projects = useMemo(() => projectsToPick<{ name: string; alias?: string }>(own, every), [own, every]);

  useEffect(() => {
    if (!all) {
      return undefined;
    }
    let live = true;
    Promise.resolve(getProjectList({ page: 0, pageSize: 0 })).then(
      (res: any) => live && setEvery(res?.projects || []),
      () => live && setEvery([])
    );
    return () => {
      live = false;
    };
  }, [all, own]);

  useEffect(() => {
    if (!userInfo?.name || (all && !every)) {
      return;
    }
    const want = resolved ? current : askedProject();
    const project = resolveProject(
      want,
      projects.map((p) => p.name),
      all
    );
    if (!resolved || project !== current) {
      dispatch({ type: 'currentProject/setProject', payload: project });
    }
  }, [userInfo?.name, projects, every, all, resolved, current, dispatch]);

  if (!userInfo?.name || projects.length === 0) {
    return null;
  }
  const options = [
    ...(all ? [{ label: i18n.t('All projects').toString(), value: allProjects }] : []),
    ...projects.map((p) => ({ label: p.alias || p.name, value: p.name })),
  ];
  return (
    <Select
      className="project-picker"
      label={<AiOutlineProject className="project-picker-icon" />}
      value={current}
      dataSource={options}
      locale={locale().Select}
      autoWidth={false}
      onChange={(value: string) => dispatch({ type: 'currentProject/setProject', payload: value || allProjects })}
      aria-label={i18n.t('Project').toString()}
    />
  );
};

export const ProjectPicker = connect((store: any) => ({
  userInfo: store.user.userInfo,
  current: store.currentProject.current,
  resolved: store.currentProject.resolved,
}))(ProjectPickerView);
