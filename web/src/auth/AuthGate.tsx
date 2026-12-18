import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import type { ReactNode } from "react";
import { useSearchParams } from "react-router";
import { useWorkspaceApi } from "../api/WorkspaceApiProvider";
import { ApiError } from "../api/types";
import type { Me } from "../api/types";
import { MeContext } from "./useMe";
import { TEXT_LOADING } from "../text";
import "./AuthGate.css";

const LOGIN_PATH = "/api/auth/login";
const LOGIN_ERROR_PARAM = "login_error";
const STATUS_UNAUTHORIZED = 401;
const ME_QUERY_KEY = ["me"];

const TEXT_LOGIN = "Discord でログイン";
const TEXT_NOT_MEMBER = "このサーバの参加者だけが使えます";
const TEXT_STATE = "ログインをやり直してください";
const TEXT_FAILED = "ログインに失敗しました。もう一度お試しください";
const TEXT_LOAD_ERROR = "読み込みに失敗しました。時間をおいて再読み込みしてください";
const TEXT_READ_ONLY = "閲覧のみ";
const TEXT_LOGOUT = "ログアウト";
const TEXT_LOGOUT_FAILED = "ログアウトに失敗しました。もう一度お試しください";

function loginErrorText(reason: string): string {
  switch (reason) {
    case "not_member":
      return TEXT_NOT_MEMBER;
    case "state":
      return TEXT_STATE;
    default:
      return TEXT_FAILED;
  }
}

function SignedOut(props: { message: string | null }): React.JSX.Element {
  return (
    <main className="auth-center">
      <div className="card auth-card">
        {props.message !== null && <p role="alert">{props.message}</p>}
        <a className="auth-login-link" href={LOGIN_PATH}>
          {TEXT_LOGIN}
        </a>
      </div>
    </main>
  );
}

function Header(props: { me: Me; logoutFailed: boolean; onLogout: () => void }): React.JSX.Element {
  return (
    <header className="auth-header">
      <span className="auth-user-name">{props.me.name}</span>
      {!props.me.isStaff && <span className="auth-read-only">{TEXT_READ_ONLY}</span>}
      <button type="button" onClick={props.onLogout}>
        {TEXT_LOGOUT}
      </button>
      {props.logoutFailed && (
        <span role="alert" className="auth-logout-failed">
          {TEXT_LOGOUT_FAILED}
        </span>
      )}
    </header>
  );
}

export function AuthGate(props: { children: ReactNode }): React.JSX.Element {
  const api = useWorkspaceApi();
  const [searchParams] = useSearchParams();
  const [loggedOut, setLoggedOut] = useState(false);
  const [logoutFailed, setLogoutFailed] = useState(false);
  const meQuery = useQuery({ queryKey: ME_QUERY_KEY, queryFn: () => api.me() });

  const logout = async (): Promise<void> => {
    try {
      await api.logout();
    } catch {
      setLogoutFailed(true);
      return;
    }
    setLoggedOut(true);
  };

  if (loggedOut) {
    return <SignedOut message={null} />;
  }
  if (meQuery.isPending) {
    return (
      <main className="auth-center">
        <p className="card auth-card">{TEXT_LOADING}</p>
      </main>
    );
  }
  if (meQuery.error instanceof ApiError) {
    if (meQuery.error.body.code === "not_member") {
      return <SignedOut message={TEXT_NOT_MEMBER} />;
    }
    if (meQuery.error.status === STATUS_UNAUTHORIZED) {
      const reason = searchParams.get(LOGIN_ERROR_PARAM);
      return <SignedOut message={reason === null ? null : loginErrorText(reason)} />;
    }
  }
  if (meQuery.data === undefined) {
    return (
      <main className="auth-center">
        <p role="alert" className="card auth-card">
          {TEXT_LOAD_ERROR}
        </p>
      </main>
    );
  }
  return (
    <MeContext.Provider value={meQuery.data}>
      <Header me={meQuery.data} logoutFailed={logoutFailed} onLogout={() => void logout()} />
      {props.children}
    </MeContext.Provider>
  );
}
