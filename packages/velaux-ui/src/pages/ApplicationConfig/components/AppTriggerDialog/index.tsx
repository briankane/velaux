import { Button, Card, Checkbox, Field, Form, Grid, Input, Message, Select } from '@alifd/next';
import React from 'react';

import { createAppTrigger, updateAppTrigger } from '../../../../api/application';
import ModalWithFooter from '../../../../components/ModalWithFooter';
import Permission from '../../../../components/Permission';
import i18n from '../../../../i18n';
import type { ApplicationTrigger } from '@velaux/data';
import { actionTypes, appEvents, fromForm, sourceTypes, stepActions, toForm } from '../../../../utils/appTrigger';
import { locale } from '../../../../utils/locale';

const { Row, Col } = Grid;

type Props = {
  appName: string;
  project: string;
  trigger?: ApplicationTrigger;
  onClose: () => void;
  onOK: () => void;
};

type State = {
  saving: boolean;
};

const resourceEvents = ['create', 'update', 'delete'];
const durationRule = {
  pattern: /^([0-9]+(\.[0-9]+)?(ns|us|ms|s|m|h))+$/,
  message: i18n.t('A duration, such as 30s or 10m').toString(),
};

// AppTriggerDialog adds or edits one of the Application's spec.triggers: what
// fires it, an optional filter, what it does, and its timing. KubeVela checks
// it on save and the dialog shows why it was refused.
class AppTriggerDialog extends React.Component<Props, State> {
  field: Field;

  constructor(props: Props) {
    super(props);
    this.field = new Field(this, { values: toForm(props.trigger) });
    this.state = { saving: false };
  }

  onSubmit = () => {
    this.field.validate((error: any, values: any) => {
      if (error) {
        return;
      }
      const { appName, trigger } = this.props;
      const t = fromForm(values, trigger);
      this.setState({ saving: true });
      const request = trigger ? updateAppTrigger(appName, trigger.name, t) : createAppTrigger(appName, t);
      request
        .then((res) => {
          if (res) {
            Message.success(trigger ? i18n.t('Trigger updated') : i18n.t('Trigger added'));
            this.props.onOK();
          }
        })
        .finally(() => this.setState({ saving: false }));
    });
  };

  text = (name: string, label: string, help?: string, placeholder?: string, required?: boolean) => (
    <Col span={12} style={{ padding: '0 8px' }}>
      <Form.Item label={i18n.t(label).toString()} help={help && i18n.t(help).toString()} required={required}>
        <Input
          {...this.field.init(name, {
            rules: required ? [{ required: true, message: i18n.t('Required').toString() }] : [],
          })}
          placeholder={placeholder}
        />
      </Form.Item>
    </Col>
  );

  sourceFields = (type: string) => {
    const init = this.field.init;
    switch (type) {
      case 'resource-watcher':
        return (
          <Row wrap={true}>
            {this.text('resource-watcher.apiVersion', 'API Version', undefined, 'v1', true)}
            {this.text('resource-watcher.kind', 'Kind', undefined, 'Secret', true)}
            {this.text('resource-watcher.name', 'Object Name', 'Empty watches every one in the namespace.')}
            <Col span={12} style={{ padding: '0 8px' }}>
              <Form.Item label={i18n.t('Events').toString()} help={i18n.t('Empty fires on every event.').toString()}>
                <Select
                  {...init('resource-watcher.events')}
                  mode="multiple"
                  dataSource={resourceEvents}
                  locale={locale().Select}
                />
              </Form.Item>
            </Col>
          </Row>
        );
      case 'cronjob':
        return (
          <Row wrap={true}>
            {this.text('cronjob.schedule', 'Schedule', undefined, '0 2 * * *', true)}
            {this.text('cronjob.timeZone', 'Time Zone', 'Empty is UTC.', 'Europe/Dublin')}
          </Row>
        );
      case 'app-event':
        return (
          <Row wrap={true}>
            <Col span={24} style={{ padding: '0 8px' }}>
              <Form.Item
                required
                label={i18n.t('Events').toString()}
                help={i18n.t('Fires when one of these happens to the application.').toString()}
              >
                <Select
                  {...init('app-event.events', { rules: [{ required: true, message: i18n.t('Pick an event') }] })}
                  mode="multiple"
                  dataSource={appEvents}
                  locale={locale().Select}
                />
              </Form.Item>
            </Col>
            {this.text('app-event.name', 'Application', 'Empty is this one.', 'shop')}
            {this.text('app-event.step', 'Workflow Step', 'For the workflow events, only at this step.', 'approve')}
          </Row>
        );
      case 'helm-repository':
        return (
          <Row wrap={true}>
            {this.text('helm-repository.registry', 'Registry', 'A registry configured in the cluster.', '', true)}
            {this.text('helm-repository.chart', 'Chart', undefined, '', true)}
            {this.text('helm-repository.version', 'Version', 'A semver range.', '>=1.0.0')}
            {this.text('helm-repository.interval', 'Poll Every', 'Empty is 5m.', '5m')}
          </Row>
        );
      case 'oci':
        return (
          <Row wrap={true}>
            {this.text('oci.registry', 'Registry', 'A registry configured in the cluster.', '', true)}
            {this.text('oci.repository', 'Repository', undefined, '', true)}
            {this.text('oci.tag', 'Tag', 'Fires when the tag moves. Or give a version range.', 'latest')}
            {this.text('oci.version', 'Version', 'A semver range over the tags.', '>=1.0.0')}
            {this.text('oci.interval', 'Poll Every', 'Empty is 5m.', '5m')}
          </Row>
        );
      case 'git':
        return (
          <Row wrap={true}>
            {this.text('git.registry', 'Registry', 'A registry configured in the cluster.', '', true)}
            {this.text('git.ref', 'Branch', 'Fires on a new commit. Or give a version range.', 'main')}
            {this.text('git.version', 'Version', 'A semver range over the tags.', '>=1.0.0')}
            {this.text('git.interval', 'Poll Every', 'Empty is 5m.', '5m')}
          </Row>
        );
      default:
        return null;
    }
  };

  render() {
    const { onClose, trigger, appName, project } = this.props;
    const init = this.field.init;
    const sourceType = this.field.getValue<string>('sourceType');
    const actionType = this.field.getValue<string>('actionType');
    return (
      <ModalWithFooter
        title={trigger ? i18n.t('Edit Trigger') : i18n.t('New Trigger')}
        onClose={onClose}
        extButtons={[
          <Button key="cancel" type="secondary" onClick={onClose}>
            {i18n.t('Cancel').toString()}
          </Button>,
          <Permission
            key="submit"
            request={{
              resource: `project:${project}/application:${appName}/appTrigger:${trigger ? trigger.name : '*'}`,
              action: trigger ? 'update' : 'create',
            }}
            project={project}
          >
            <Button type="primary" onClick={this.onSubmit} loading={this.state.saving}>
              {trigger ? i18n.t('Update').toString() : i18n.t('Create').toString()}
            </Button>
          </Permission>,
        ]}
      >
        <Form field={this.field}>
          <Card contentHeight="auto" title={i18n.t('When').toString()}>
            <Row wrap={true}>
              <Col span={12} style={{ padding: '0 8px' }}>
                <Form.Item label={i18n.t('Name').toString()} required>
                  <Input
                    {...init('name', {
                      rules: [
                        { required: true, message: i18n.t('Required').toString() },
                        {
                          pattern: /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/,
                          message: i18n.t('Lower case letters, numbers and hyphens').toString(),
                        },
                      ],
                    })}
                    disabled={!!trigger}
                    placeholder="on-rotate"
                  />
                </Form.Item>
              </Col>
              <Col span={12} style={{ padding: '0 8px' }}>
                <Form.Item label={i18n.t('Source').toString()} required>
                  <Select {...init('sourceType')} dataSource={sourceTypes} locale={locale().Select} />
                </Form.Item>
              </Col>
            </Row>
            {this.sourceFields(sourceType)}
            <Row wrap={true}>
              <Col span={24} style={{ padding: '0 8px' }}>
                <Form.Item
                  label={i18n.t('Filter').toString()}
                  help={i18n
                    .t(
                      'Fires only when true: CUE, or CEL written $( ), over context.event, context.data and context.changed.'
                    )
                    .toString()}
                >
                  <Input {...init('filter')} placeholder="context.changed.data != _|_" />
                </Form.Item>
              </Col>
            </Row>
          </Card>
          <Card contentHeight="auto" title={i18n.t('Then').toString()} style={{ marginTop: 16 }}>
            <Row wrap={true}>
              <Col span={12} style={{ padding: '0 8px' }}>
                <Form.Item label={i18n.t('Action').toString()} required>
                  <Select {...init('actionType')} dataSource={actionTypes} locale={locale().Select} />
                </Form.Item>
              </Col>
              {stepActions.includes(actionType) &&
                this.text(
                  'step',
                  'Step',
                  actionType === 'restart-step' ? undefined : 'Empty acts on the whole workflow.',
                  '',
                  actionType === 'restart-step'
                )}
              {actionType === 'pause-reconciliation' && (
                <Col span={12} style={{ padding: '0 8px' }}>
                  <Form.Item label=" ">
                    <span className="app-trigger-action-hint">
                      {i18n
                        .t('Stops applying changes until resumed. Triggers keep firing, so another can resume it.')
                        .toString()}
                    </span>
                  </Form.Item>
                </Col>
              )}
              {actionType === 'restart-component' &&
                this.text('component', 'Component', 'Its name on the Components tab.', '', true)}
              {actionType === 'update-revision' &&
                this.text('version', 'Version', 'Empty bumps the last number of the publishVersion.', 'v1.2.0')}
            </Row>
            <Row wrap={true}>
              <Col span={8} style={{ padding: '0 8px' }}>
                <Form.Item label={i18n.t('Debounce').toString()} help={i18n.t('Wait for quiet.').toString()}>
                  <Input {...init('debounce', { rules: [durationRule] })} placeholder="10s" />
                </Form.Item>
              </Col>
              <Col span={8} style={{ padding: '0 8px' }}>
                <Form.Item
                  label={i18n.t('Cooldown').toString()}
                  help={i18n.t('Least time between firings.').toString()}
                >
                  <Input {...init('cooldown', { rules: [durationRule] })} placeholder="1m" />
                </Form.Item>
              </Col>
              <Col span={8} style={{ padding: '0 8px' }}>
                <Form.Item label={i18n.t('Concurrency').toString()}>
                  <Select
                    {...init('concurrency')}
                    hasClear
                    placeholder={i18n.t('One after another').toString()}
                    dataSource={[
                      { label: i18n.t('Allow').toString(), value: 'Allow' },
                      { label: i18n.t('Forbid').toString(), value: 'Forbid' },
                    ]}
                    locale={locale().Select}
                  />
                </Form.Item>
              </Col>
            </Row>
            <Row>
              <Col span={24} style={{ padding: '0 8px' }}>
                <Checkbox
                  checked={!!this.field.getValue('suspend')}
                  onChange={(on: boolean) => this.field.setValue('suspend', on)}
                >
                  {i18n.t('Suspended: kept, but does not fire').toString()}
                </Checkbox>
              </Col>
            </Row>
          </Card>
        </Form>
      </ModalWithFooter>
    );
  }
}

export default AppTriggerDialog;
