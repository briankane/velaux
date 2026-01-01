import type { ApplicationBase } from '@velaux/data';
import { Message } from '@alifd/next';
import { Link } from 'dva/router';
import React from 'react';

import type { ApplicationTemplate } from '../../api/appTemplate';
import { Translation } from '../../components/Translation';
import { settingsLink, templateTitle } from './settings';
import './index.less';

// TemplateNotice says where to change what a page shows, on an application its template makes.
export const TemplateNotice = (props: { app?: ApplicationBase; template?: ApplicationTemplate }) => {
  const { app, template } = props;
  if (!app?.template) {
    return null;
  }
  return (
    <Message type="notice" className="template-notice">
      <Translation>Read only. This application is made from the template</Translation>{' '}
      <strong>{template ? templateTitle(template) : `${app.template.name} ${app.template.version}`}</strong>.{' '}
      <Link to={settingsLink(app.name)}>
        <Translation>Change it in Settings</Translation>
      </Link>
    </Message>
  );
};
