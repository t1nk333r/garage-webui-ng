/**
 * What each `?error=` code from the single sign-on callback means
 * (`oidcFail` in backend/router/oidc.go). The server sends codes only, never
 * the provider's own text.
 */
export const ssoErrorMessage = (code: string, name: string) => {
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
