import { assumeRole, decide, endSessions, hubRoles, loadApprovals, loadSessions } from '../api/sessions';
import type { ApprovalRequest, Sessions } from '../api/sessions';
import { allProjects } from '../utils/currentProject';

// sessions is what the person may assume in the current project, or over the hub when every project is picked, the sessions they hold or wait on there, and the
// assumptions waiting for their approval anywhere.
const sessions: any = {
  namespace: 'sessions',
  state: {
    project: '',
    sessions: undefined,
    dialog: false,
    approvalsOpen: false,
    requests: [] as ApprovalRequest[],
    // changed counts opened and ended sessions, so pages reload what the person may do.
    changed: 0,
  },
  reducers: {
    set(state: any, { payload }: { payload: any }) {
      return { ...state, ...payload };
    },
  },
  effects: {
    *load({ payload }: { payload: string }, { call, put, select }: { call: any; put: any; select: any }) {
      // Across every project, it is the hub's own roles that may be assumed.
      const project = !payload || payload === allProjects ? hubRoles : payload;
      const before: { project: string; sessions?: Sessions; changed: number } = yield select((s: any) => s.sessions);
      if (before.project !== project) {
        yield put({ type: 'set', payload: { project, sessions: undefined } });
      }
      try {
        const result: Sessions = yield call(loadSessions, project);
        const wasOpen = (before.sessions?.open || []).some((o: any) => o.phase === 'Open');
        const isOpen = (result?.open || []).some((o: any) => o.phase === 'Open');
        yield put({ type: 'set', payload: { sessions: result } });
        if (before.project === project && wasOpen !== isOpen) {
          // An approval came through, or the session ended: what the person may do changed.
          yield put({ type: 'set', payload: { changed: before.changed + 1 } });
          yield put({ type: 'user/getLoginUserInfo' });
        }
      } catch (e) {
        // A project with nothing to assume shows nothing.
      }
    },
    *assume(
      {
        payload,
        callback,
      }: {
        payload: { role: string; duration?: string; reason?: string; exemption?: boolean };
        callback?: (err?: string) => void;
      },
      { call, put, select }: { call: any; put: any; select: any }
    ) {
      const { project, changed } = yield select((s: any) => s.sessions);
      try {
        const result: Sessions = yield call(assumeRole, project, payload);
        yield put({ type: 'set', payload: { sessions: result, dialog: false, changed: changed + 1 } });
        yield put({ type: 'user/getLoginUserInfo' });
        callback?.();
      } catch (e: any) {
        callback?.(e?.Message || 'The hub refused the session');
      }
    },
    *end(_: any, { call, put, select }: { call: any; put: any; select: any }) {
      const { project, changed } = yield select((s: any) => s.sessions);
      const result: Sessions = yield call(endSessions, project);
      yield put({ type: 'set', payload: { sessions: result, changed: changed + 1 } });
      yield put({ type: 'user/getLoginUserInfo' });
    },
    *loadApprovals(_: any, { call, put }: { call: any; put: any }) {
      try {
        const result: { requests: ApprovalRequest[] } = yield call(loadApprovals);
        yield put({ type: 'set', payload: { requests: result?.requests || [] } });
      } catch (e) {
        // Without tenancy there is nothing to approve.
      }
    },
    *decide(
      { payload }: { payload: { id: string; decision: 'Approve' | 'Deny' } },
      { call, put }: { call: any; put: any }
    ) {
      const result: { requests: ApprovalRequest[] } = yield call(decide, payload.id, payload.decision);
      yield put({ type: 'set', payload: { requests: result?.requests || [] } });
    },
  },
};

export default sessions;
