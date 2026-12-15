import garageLogo from "@/assets/garage-logo.svg";
import { PROJECT_URL } from "@/lib/consts";
import { cn } from "@/lib/utils";
import { CircleAlert, Eye, EyeOff, Globe } from "lucide-react";
import { KeyboardEvent, ReactNode, useState } from "react";
import { UseFormRegisterReturn } from "react-hook-form";
import ReplicationDiagram from "./replication-diagram";

/**
 * The refined design's screen for signing in and first-run setup: the form
 * column on the left and, from 1024px, the replication panel on the right.
 * `children` are the column's parts after the host and heading; each one
 * fades up in turn on load (`.rf-login-enter` in refined.css).
 */
export const RefinedAuthShell = ({
  title,
  lead,
  children,
}: {
  title: string;
  lead: string;
  children: ReactNode;
}) => (
  <div className="rf-login">
    <div className="rf-login-side">
      <header className="rf-login-brand">
        <img src={garageLogo} alt="" className="h-6 w-auto" />
        <span className="text-[0.9375rem] font-semibold tracking-[-0.01em]">
          Garage
          <span className="rf-muted ml-1.5 font-medium">WebUI-NG</span>
        </span>
      </header>

      <main className="rf-login-main">
        <div className="rf-login-column rf-login-enter">
          <p className="rf-login-host">
            <Globe size={13} aria-hidden="true" />
            {window.location.host}
          </p>
          <h1 className="rf-login-title">
            <span>{title}</span>
          </h1>
          <p className="rf-muted">{lead}</p>
          {children}
        </div>
      </main>

      <footer className="rf-login-foot">
        <a
          href="https://garagehq.deuxfleurs.fr/documentation/"
          target="_blank"
          rel="noreferrer"
        >
          Garage docs
        </a>
        <a href={PROJECT_URL} target="_blank" rel="noreferrer">
          WebUI-NG on GitHub
        </a>
      </footer>
    </div>

    <aside className="rf-login-panel" aria-hidden="true">
      <ReplicationDiagram />
    </aside>
  </div>
);

/** A refused sign-in or setup, said where the eye already is. */
export const AuthNotice = ({ children }: { children: ReactNode }) => (
  <div role="alert" className="rf-login-alert">
    <CircleAlert size={16} aria-hidden="true" className="mt-0.5 shrink-0" />
    <span>{children}</span>
  </div>
);

type FieldProps = {
  id: string;
  label: string;
  registration: UseFormRegisterReturn;
  error?: string;
  /** Shown under the field while it has no error. */
  hint?: string;
  autoComplete: string;
  autoFocus?: boolean;
};

/** A labeled text field with its error or hint under it. */
export const AuthField = ({
  id,
  label,
  registration,
  error,
  hint,
  autoComplete,
  autoFocus,
}: FieldProps) => (
  <div className="rf-login-field">
    <label htmlFor={id}>{label}</label>
    <input
      id={id}
      className={cn("input w-full", error && "input-error")}
      autoComplete={autoComplete}
      autoCapitalize="none"
      spellCheck={false}
      autoFocus={autoFocus}
      aria-invalid={error ? true : undefined}
      aria-describedby={error || hint ? `${id}-note` : undefined}
      {...registration}
    />
    <FieldNote id={id} error={error} hint={hint} />
  </div>
);

/**
 * A password field with a show/hide button and a Caps Lock warning, which
 * takes the place of the hint while it lasts.
 */
export const AuthPasswordField = ({
  id,
  label,
  registration,
  error,
  hint,
  autoComplete,
  autoFocus,
}: FieldProps) => {
  const [shown, setShown] = useState(false);
  const [capsLock, setCapsLock] = useState(false);
  const watchCapsLock = (e: KeyboardEvent<HTMLInputElement>) =>
    setCapsLock(e.getModifierState?.("CapsLock") ?? false);
  const note = capsLock ? "Caps Lock is on." : hint;

  return (
    <div className="rf-login-field">
      <label htmlFor={id}>{label}</label>
      <div className="relative">
        <input
          id={id}
          type={shown ? "text" : "password"}
          className={cn("input w-full pr-11", error && "input-error")}
          autoComplete={autoComplete}
          autoFocus={autoFocus}
          aria-invalid={error ? true : undefined}
          aria-describedby={error || note ? `${id}-note` : undefined}
          onKeyDown={watchCapsLock}
          onKeyUp={watchCapsLock}
          {...registration}
          onBlur={(e) => {
            setCapsLock(false);
            return registration.onBlur(e);
          }}
        />
        <button
          type="button"
          className="rf-login-reveal"
          aria-label={shown ? "Hide password" : "Show password"}
          aria-pressed={shown}
          onClick={() => setShown((v) => !v)}
        >
          {shown ? (
            <EyeOff size={16} aria-hidden="true" />
          ) : (
            <Eye size={16} aria-hidden="true" />
          )}
        </button>
      </div>
      <FieldNote id={id} error={error} hint={note} warn={capsLock} />
    </div>
  );
};

const FieldNote = ({
  id,
  error,
  hint,
  warn,
}: {
  id: string;
  error?: string;
  hint?: string;
  warn?: boolean;
}) =>
  error ? (
    <p id={`${id}-note`} className="rf-login-field-error">
      {error}
    </p>
  ) : hint ? (
    <p
      id={`${id}-note`}
      className={warn ? "rf-login-field-warn" : "rf-login-field-hint"}
    >
      {hint}
    </p>
  ) : null;
