import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import type { ReactNode } from "react";
import { Link, useSearchParams } from "react-router";
import { useWorkspaceApi } from "../api/WorkspaceApiProvider";
import { ApiError } from "../api/types";
import type { Me } from "../api/types";
import { MeContext } from "./useMe";
import { TEXT_LOADING } from "../text";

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
const TEXT_NAV_PAGES = "ページ";
const TEXT_NAV_TABLES = "表";
const TEXT_NAV_TRASH = "ゴミ箱";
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
    <main>
      {props.message !== null && <p role="alert">{props.message}</p>}
      <a href={LOGIN_PATH}>{TEXT_LOGIN}</a>
    </main>
  );
}

function Header(props: { me: Me; logoutFailed: boolean; onLogout: () => void }): React.JSX.Element {
  return (
    <header>
      <nav>
        <Link to="/">{TEXT_NAV_PAGES}</Link>
        <Link to="/tables">{TEXT_NAV_TABLES}</Link>
        <Link to="/trash">{TEXT_NAV_TRASH}</Link>
      </nav>
      <span>{props.me.name}</span>
      {!props.me.isStaff && <span>{TEXT_READ_ONLY}</span>}
      <button type="button" onClick={props.onLogout}>
        {TEXT_LOGOUT}
      </button>
      {props.logoutFailed && <span role="alert">{TEXT_LOGOUT_FAILED}</span>}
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
    return <p>{TEXT_LOADING}</p>;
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
    return <p role="alert">{TEXT_LOAD_ERROR}</p>;
  }
  return (
    <MeContext.Provider value={meQuery.data}>
      <Header me={meQuery.data} logoutFailed={logoutFailed} onLogout={() => void logout()} />
      {props.children}
    </MeContext.Provider>
  );
}
