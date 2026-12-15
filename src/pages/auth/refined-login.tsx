import {
  AuthField,
  AuthNotice,
  AuthPasswordField,
  RefinedAuthShell,
} from "@/components/refined/refined-auth-shell";
import { useAuth } from "@/hooks/useAuth";
import { API_URL, APIError } from "@/lib/api";
import { asSentence, cn } from "@/lib/utils";
import { zodResolver } from "@hookform/resolvers/zod";
import { KeyRound } from "lucide-react";
import { useId } from "react";
import { useForm } from "react-hook-form";
import { useSearchParams } from "react-router-dom";
import { useLogin } from "./hooks";
import { loginSchema } from "./schema";
import { ssoErrorMessage } from "./sso-errors";

/** The failed password sign-in, said in a sentence. */
const loginErrorMessage = (err: Error) => {
  if (err instanceof APIError && err.status === 401) {
    return "The username or password is wrong.";
  }
  if (err instanceof APIError && err.status === 429) {
    return "Too many sign-in attempts. Wait a minute and try again.";
  }
  return asSentence(err.message) || "Sign-in failed. Try again.";
};

/**
 * The refined design's login. With single sign-on on, the provider is the
 * first way in and the password form follows it; otherwise the password form
 * stands alone. A failed password sign-in shows under the form rather than as
 * a toast.
 */
export default function RefinedLogin() {
  const form = useForm({
    resolver: zodResolver(loginSchema),
    defaultValues: { username: "", password: "" },
  });
  const login = useLogin({ onError: () => {} });
  const { oidc } = useAuth();
  const [searchParams] = useSearchParams();
  const ssoError = searchParams.get("error");
  const id = useId();
  const { errors } = form.formState;

  return (
    <RefinedAuthShell
      title="Sign in to Garage"
      lead={
        oidc.enabled
          ? `Use your ${oidc.name} account or a password.`
          : "Enter your username and password."
      }
    >
      {ssoError ? (
        <AuthNotice>{ssoErrorMessage(ssoError, oidc.name)}</AuthNotice>
      ) : null}

      {oidc.enabled ? (
        <>
          {/* A full page load, not a router link: the server answers with a
              redirect to the provider. */}
          <a href={`${API_URL}/auth/oidc/login`} className="btn btn-primary w-full">
            <KeyRound size={17} aria-hidden="true" />
            Sign in with {oidc.name}
          </a>
          <div className="rf-login-divider">or use a password</div>
        </>
      ) : null}

      <form
        noValidate
        className="space-y-4"
        onSubmit={form.handleSubmit((v) => login.mutate(v))}
      >
        <AuthField
          id={`${id}-username`}
          label="Username"
          autoComplete="username"
          autoFocus={!oidc.enabled}
          registration={form.register("username")}
          error={errors.username?.message}
        />
        <AuthPasswordField
          id={`${id}-password`}
          label="Password"
          autoComplete="current-password"
          registration={form.register("password")}
          error={errors.password?.message}
        />

        {login.error ? (
          <AuthNotice>{loginErrorMessage(login.error)}</AuthNotice>
        ) : null}

        <button
          type="submit"
          className={cn("btn w-full", oidc.enabled ? "btn-outline" : "btn-primary")}
          disabled={login.isPending}
        >
          {login.isPending ? (
            <span className="loading loading-spinner loading-sm" aria-hidden="true" />
          ) : null}
          Sign in
        </button>
      </form>
    </RefinedAuthShell>
  );
}
