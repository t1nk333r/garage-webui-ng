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
import { useStore } from "zustand";
import appStore from "@/stores/app-store";
import { ssoErrorMessage } from "./sso-errors";
import RefinedLogin from "./refined-login";

/**
 * The login page in the design chosen in Settings → Appearance. The refined
 * design has its own layout (refined-login.tsx); the original keeps the card
 * it shipped with.
 */
export default function LoginPage() {
  const design = useStore(appStore, (s) => s.design);
  return design === "original" ? <OriginalLogin /> : <RefinedLogin />;
}

function OriginalLogin() {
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
      <Card className="w-full max-w-md" bordered>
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
