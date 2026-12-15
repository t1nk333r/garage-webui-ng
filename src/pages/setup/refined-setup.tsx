import {
  AuthField,
  AuthNotice,
  AuthPasswordField,
  RefinedAuthShell,
} from "@/components/refined/refined-auth-shell";
import { asSentence } from "@/lib/utils";
import { useId } from "react";
import { UseFormReturn } from "react-hook-form";
import { z } from "zod";
import { useSetup } from "./hooks";
import { setupSchema } from "./schema";

type Props = {
  form: UseFormReturn<z.infer<typeof setupSchema>>;
  setup: ReturnType<typeof useSetup>;
};

/**
 * The refined design's first-run wizard, on the same screen as the login.
 * SetupPage keeps the form, the mutation and the guards, so both designs
 * share them.
 */
export default function RefinedSetup({ form, setup }: Props) {
  const id = useId();
  const { errors } = form.formState;

  return (
    <RefinedAuthShell
      title="Set up Garage WebUI-NG"
      lead="Create the administrator account for this instance. You can add more users later in Settings."
    >
      <form
        noValidate
        className="space-y-4"
        onSubmit={form.handleSubmit((v) => setup.mutate(v))}
      >
        <AuthField
          id={`${id}-username`}
          label="Username"
          autoComplete="username"
          autoFocus
          registration={form.register("username")}
          error={errors.username?.message}
        />
        <AuthPasswordField
          id={`${id}-password`}
          label="Password"
          autoComplete="new-password"
          hint="At least 10 characters."
          registration={form.register("password")}
          error={errors.password?.message}
        />
        <AuthPasswordField
          id={`${id}-confirm`}
          label="Confirm password"
          autoComplete="new-password"
          registration={form.register("confirmPassword")}
          error={errors.confirmPassword?.message}
        />

        {setup.error ? (
          <AuthNotice>
            {asSentence(setup.error.message) || "Setup failed. Try again."}
          </AuthNotice>
        ) : null}

        <button
          type="submit"
          className="btn btn-primary w-full"
          disabled={setup.isPending}
        >
          {setup.isPending ? (
            <span className="loading loading-spinner loading-sm" aria-hidden="true" />
          ) : null}
          Create administrator
        </button>
      </form>
    </RefinedAuthShell>
  );
}
