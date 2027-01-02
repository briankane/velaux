import { Button, Table, Dialog, Message, Tag } from '@alifd/next';
import { Link } from 'dva/router';
import React, { Fragment, Component } from 'react';

import { deleteProject } from '../../api/project';
import { addProject, loadTenantSettings } from '../../api/tenantSettings';
import { ListTitle as Title } from '../../components/ListTitle';
import { NameDialog } from '../../components/NameDialog';
import { Translation } from '../../components/Translation';
import type { NameAlias , Project } from '@velaux/data';
import { momentDate } from '../../utils/common';
import { locale } from '../../utils/locale';
import { tenantName } from '../../utils/tenantBase';
import { connect } from 'dva';
import { LoginUserInfo } from '@velaux/data';
import i18n from '../../i18n';

type Props = {
  dispatch: ({}) => void;
  userInfo?: LoginUserInfo;
};

type State = {
  isLoading: boolean;
  /** mayCreate is set for an admin of the Tenant the page is in. */
  mayCreate?: boolean;
  naming?: boolean;
};

@connect((store: any) => {
  return { ...store.user };
})
class MyProjectList extends Component<Props, State> {
  constructor(props: Props) {
    super(props);
    this.state = {
      isLoading: false,
    };
  }
  componentDidMount() {
    if (tenantName()) {
      loadTenantSettings(tenantName())
        .then((s) => this.setState({ mayCreate: s?.can?.projects }))
        // Somebody who may not see the Tenant's settings creates no projects in it.
        .catch(() => {});
    }
  }

  onCreate = (name: string) => {
    this.setState({ naming: false });
    addProject(tenantName(), name)
      .then(() => {
        Message.success(<Translation>Create project success</Translation>);
        this.loadUserInfo();
      })
      .catch((e: any) => Message.error(e?.Message || i18n.t('The hub refused the change').toString()));
  };

  loadUserInfo = () => {
    this.setState({ isLoading: true });
    this.props.dispatch({
      type: 'user/getLoginUserInfo',
      callback: () => {
        this.setState({ isLoading: false });
      },
    });
  };

  onDelete = (record: Project) => {
    Dialog.confirm({
      content: 'Are you sure you want to delete the project',
      onOk: () => {
        const { name } = record;
        if (name) {
          deleteProject({ name })
            .then((res) => {
              if (res) {
                Message.success(<Translation>Project deleted successfully</Translation>);
                this.loadUserInfo();
              }
            })
            .catch();
        }
      },
      locale: locale().Dialog,
    });
  };

  render() {
    const columns = [
      {
        key: 'name',
        title: <Translation>Name</Translation>,
        dataIndex: 'name',
        cell: (v: string) => {
          return (
            <span>
              <Link to={`/projects/${v}`}>{v}</Link>
            </span>
          );
        },
      },
      {
        key: 'alias',
        title: <Translation>Alias</Translation>,
        dataIndex: 'alias',
        cell: (v: string) => {
          return <span>{v}</span>;
        },
      },
      {
        key: 'description',
        title: <Translation>Description</Translation>,
        dataIndex: 'description',
        cell: (v: string) => {
          return <span>{v}</span>;
        },
      },
      {
        key: 'owner',
        title: <Translation>Owner</Translation>,
        dataIndex: 'owner',
        cell: (v: NameAlias) => {
          return <span>{v && v.alias ? `${v.alias} (${v.name})` : v.name}</span>;
        },
      },
      {
        key: 'joinTime',
        title: <Translation>Join Time</Translation>,
        dataIndex: 'joinTime',
        cell: (v: string) => {
          return <span>{momentDate(v)}</span>;
        },
      },
      {
        key: 'roles',
        title: <Translation>Roles</Translation>,
        dataIndex: 'roles',
        cell: (v: NameAlias[]) => {
          if (!v) {
            return <span></span>;
          }
          return (
            <div>
              {v.map((role) => {
                return <Tag key={role.name}>{role.alias || role.name}</Tag>;
              })}
            </div>
          );
        },
      },
    ];

    const { Column } = Table;
    const { isLoading, mayCreate, naming } = this.state;
    const { userInfo } = this.props;
    return (
      <Fragment>
        <div className="project-list-content">
          <Title
            title="Projects"
            subTitle={i18n.t('Project are used for users and applications isolation')}
            extButtons={
              mayCreate
                ? [
                    <Button key="create" type="primary" onClick={() => this.setState({ naming: true })}>
                      <Translation>New Project</Translation>
                    </Button>,
                  ]
                : undefined
            }
          />
          {naming && (
            <NameDialog title="New Project" onClose={() => this.setState({ naming: false })} onOk={this.onCreate} />
          )}
          <Table locale={locale().Table} dataSource={userInfo?.projects} loading={isLoading}>
            {columns.map((col, key) => (
              <Column {...col} key={key} align={'left'} />
            ))}
          </Table>
        </div>
      </Fragment>
    );
  }
}

export default MyProjectList;
