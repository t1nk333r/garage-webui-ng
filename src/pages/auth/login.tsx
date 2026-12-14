import Button from "@/components/ui/button";
import { zodResolver } from "@hookform/resolvers/zod";
import { Card } from "react-daisyui";
import { useForm } from "react-hook-form";
import { loginSchema } from "./schema";
import { InputField } from "@/components/ui/input";
import { useLogin } from "./hooks";
import { useAuth } from "@/hooks/useAuth";
import { API_URL } from "@/lib/api";
import { useSearchParams } from "react-router-dom";
import { KeyRound } from "lucide-react";

/**
 * What each `?error=` code from the single sign-on callback means
 * (`oidcFail` in backend/router/oidc.go). The server sends codes only, never
 * the provider's own text.
 */
const ssoErrorMessage = (code: string, name: string) => {
  switch (code) {
    case "no_account":
      return `No account here matches your ${name} sign-in. Ask an administrator to create one with the same username.`;
    case "linked_elsewhere":
      return `This account is linked to a different ${name} identity. An administrator can remove the link in Settings → Users.`;
    case "not_allowed":
      return `Your ${name} account is not allowed to use this app.`;
    case "denied":
      return `Sign-in was canceled or refused at ${name}.`;
    case "expired":
      return "The sign-in took too long or was started in another tab. Try again.";
    case "provider_unreachable":
      return `${name} could not be reached. Sign in with your password instead.`;
    case "too_many_attempts":
      return "Too many sign-in attempts. Wait a minute and try again.";
    default:
      return `Sign-in with ${name} failed. Try again or use your password.`;
  }
};

export default function LoginPage() {
  const form = useForm({
    resolver: zodResolver(loginSchema),
    defaultValues: { username: "", password: "" },
  });
  const login = useLogin();
  const { oidc } = useAuth();
  const [searchParams] = useSearchParams();
  const ssoError = searchParams.get("error");

  return (
    <form onSubmit={form.handleSubmit((v) => login.mutate(v))}>
      <Card className="ui-auth-card w-full max-w-md" bordered>
        <Card.Body>
          <Card.Title tag="h2">Login</Card.Title>
          <p className="text-base-content/60">
            Enter your username and password.
          </p>

          {ssoError ? (
            <div role="alert" className="alert alert-error text-sm">
              {ssoErrorMessage(ssoError, oidc.name)}
            </div>
          ) : null}

          <InputField
            form={form}
            name="username"
            title="Username"
            placeholder="Enter your username"
          />

          <InputField
            form={form}
            name="password"
            title="Password"
            type="password"
            placeholder="Enter your password"
          />

          <Card.Actions className="mt-4">
            <Button
              type="submit"
              color="primary"
              className="w-full md:w-auto min-w-[100px]"
              loading={login.isPending}
            >
              Login
            </Button>
          </Card.Actions>

          {oidc.enabled ? (
            <>
              <div className="divider my-2 text-sm text-base-content/60">
                or
              </div>
              {/* A full page load, not a router link: the server answers with a
                  redirect to the provider. */}
              <a
                href={`${API_URL}/auth/oidc/login`}
                className="btn btn-outline w-full"
              >
                <KeyRound size={18} className="-ml-1" />
                Sign in with {oidc.name}
              </a>
            </>
          ) : null}
        </Card.Body>
      </Card>
    </form>
  );
}
