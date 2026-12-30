"""Prepare an isolated per-task copy of pinned poxiao33/toSub2 protocol-login.mjs
with private structured diagnostics (zero secret leakage)."""

import hashlib
import json
import os
import shutil
import stat
from pathlib import Path

PINNED_PROTOCOL_BLOB = "ff2db2507e401c29fa78705e44f5b40a3108a8c6"
BOUND_PROTOCOL_BLOB = "7d5143da87e36ad79c2d050003df99319736b866"
MAX_DIAGNOSTIC_BYTES = 1024


def replace_exact(source: str, old: str, new: str) -> str:
    if source.count(old) != 1:
        raise ValueError("unsupported_codex_runtime_layout")
    return source.replace(old, new, 1)


def codex_source(source: str) -> str:
    raw = source.encode("utf-8")
    blob_sha = hashlib.sha1(b"blob " + str(len(raw)).encode() + b"\0" + raw).hexdigest()
    if blob_sha not in (PINNED_PROTOCOL_BLOB, BOUND_PROTOCOL_BLOB):
        raise ValueError("unsupported_codex_runtime_layout")

    source = replace_exact(
        source,
        'import crypto from "node:crypto";',
        '''import crypto from "node:crypto";
import {createProtocolDiagnostics, validateCodexCallback, observeProtocolResponse, isTotpRejectionResponse} from "./openai_codex_diagnostics.mjs";
import {resolveCodexLoginPage} from "./openai_codex_login.mjs";
const protocolDiagnostic = createProtocolDiagnostics(process.env.SUB2API_PROTOCOL_DIAGNOSTIC_PATH,
  Number(process.env.SUB2API_PROTOCOL_TASK_ID));
console.log = console.warn = console.error = () => {};''',
    )
    for old, new in (
        (
            "    assertOk(result, `${method} ${url}`);",
            '    if (new URL(url).pathname === "/api/accounts/mfa/verify" && isTotpRejectionResponse(result)) throw new Error(`HTTP ${result.res.status} invalid_otp`);\n    observeProtocolResponse(result);\n    assertOk(result, `${method} ${url}`);',
        ),
        (
            "async function loginChatgptWeb(client, { chatgptBase, authBase, email, rl, password, totpSecret }) {",
            'async function loginChatgptWeb(client, { chatgptBase, authBase, email, rl, password, totpSecret }) {\n  protocolDiagnostic.mark("web_login");',
        ),
        (
            '      screen_hint: "login_or_signup",\n      login_hint: email,',
            '      screen_hint: "login",',
        ),
        (
            "  const authPage = await client.follow(signin.url, { referer: `${chatgptBase}/` });\n  console.log(`[info] Auth page: ${safeUrl(authPage.finalUrl)}`);",
            """  let authPage = await client.follow(signin.url, { referer: `${chatgptBase}/` });
  authPage = await resolveCodexLoginPage(client, authPage, {authBase, email, deviceId},
    {createSentinelHeaders, authJsonStep, getContinueUrl});""",
        ),
        (
            """async function verifyEmailOtp(client, { authBase, rl, deviceId, referer }) {
  for (;;) {
    const emailCode = await askEmailOtp(rl, client, authBase);
    try {
      const sentinelHeaders = await createSentinelHeaders(client, {
        authBase,
        deviceId,
        flow: "email_otp_validate",
      });
      const { data } = await authJsonStep(client, authBase, "POST", "/api/accounts/email-otp/validate", {
        code: emailCode,
      }, { referer, headers: sentinelHeaders });
      return data;
    } catch (error) {
      if (!isRejectedEmailOtpError(error)) throw error;
      console.log("[email-otp-rejected] 邮箱验证码错误，请重新输入，或输入 r 重新发送。");
    }
  }
}""",
            """async function verifyEmailOtp() {
  protocolDiagnostic.mark("email_verification");
  throw new Error("email_otp_required");
}""",
        ),
        ('      console.log("[ok] Password accepted");', '      protocolDiagnostic.mark("password_accepted");'),
        ('  console.log("[mfa] TOTP 2FA challenge reached.");', '  protocolDiagnostic.mark("mfa_challenge");'),
        ('      console.log("[ok] 2FA verification accepted");', '      protocolDiagnostic.mark("mfa_accepted");'),
        (
            "  const callback = await continueFlow(client, authenticated);",
            '  protocolDiagnostic.mark("web_redirect");\n  const callback = await continueFlow(client, authenticated);',
        ),
        (
            "async function runCodexOauth(client, options) {",
            'async function runCodexOauth(client, options) {\n  protocolDiagnostic.mark("oauth_authorize");',
        ),
        (
            '  const { data: selected } = await authJsonStep(client, options.authBase, "POST", "/api/accounts/session/select", {',
            '  protocolDiagnostic.mark("session_select");\n  const { data: selected } = await authJsonStep(client, options.authBase, "POST", "/api/accounts/session/select", {',
        ),
        (
            "  const workspaceId = pickWorkspaceId(current);",
            '  protocolDiagnostic.mark("workspace_select");\n  const workspaceId = pickWorkspaceId(current);',
        ),
        (
            "    if (codex?.callbackUrl) {",
            """    protocolDiagnostic.mark("callback_validation");
    validateCodexCallback(codex, args.codexRedirectUri || DEFAULT_CODEX_REDIRECT_URI);
    if (codex?.callbackUrl) {""",
        ),
        (
            "async function exchangeOAuthCode({ authBase, clientId, code, codeVerifier, redirectUri, transport, cookie }) {",
            'async function exchangeOAuthCode({ authBase, clientId, code, codeVerifier, redirectUri, transport, cookie }) {\n  protocolDiagnostic.mark("token_exchange");',
        ),
        (
            "      await writeJsonAtomic(sub2apiOutPath, sub2apiExport.data);",
            '      protocolDiagnostic.mark("oauth_output");\n      await writeJsonAtomic(sub2apiOutPath, sub2apiExport.data);\n      protocolDiagnostic.mark("completed");',
        ),
        (
            "    const message = data?.error_description || data?.error || JSON.stringify(data).slice(0, 180);",
            '    observeProtocolResponse({res, text}, "token_exchange_failed");\n    const message = data?.error_description || data?.error || JSON.stringify(data).slice(0, 180);',
        ),
        ("async function ask(rl, prompt) {", 'async function ask(rl, prompt) {\n  throw new Error("interaction_required");'),
        (
            "      if (!isRejectedPasswordError(error)) throw error;",
            '      if (!isRejectedPasswordError(error)) throw error;\n      throw new Error("password_rejected");',
        ),
        (
            "      if (!isRejectedTotpError(error)) throw error;",
            '      if (!isRejectedTotpError(error)) throw error;\n      throw new Error("totp_rejected");',
        ),
        (
            "    maxProxySessionAttempts: process.env.CHATGPT_PROXY_MAX_ATTEMPTS || 10,",
            "    maxProxySessionAttempts: 1,\n    sameProxyRiskRetries: 0,\n    cloudflareSolver: false,",
        ),
        (
            "    if (!data[key]) throw new Error(`Token response missing ${key}.`);",
            '    if (typeof data[key] !== "string" || !data[key].trim()) throw new Error("credentials_incomplete");',
        ),
    ):
        source = replace_exact(source, old, new)

    source = replace_exact(
        source,
        """      } catch (error) {
        if (isSecurityCheckRequiredError(error)) throw error;
        if (!isExpiredCheckpointError(error)) throw error;
        console.log("[auth-expired] Saved login state expired; restarting email login.");
        await removeProtocolCheckpoint(checkpointPath);
        checkpoint = null;
          client = null;
          codex = null;
          await transport.prepareProxy(proxyTemplate, `${chatgptBase}/`);
          }""",
        """      } catch (error) {
        throw error;
      }""",
    )
    source = replace_exact(
        source,
        """        } catch (error) {
          if (isSecurityCheckRequiredError(error)) throw error;
          if (!isExpiredCheckpointError(error)) throw error;
          await removeProtocolCheckpoint(checkpointPath);
          if (freshLoginRestartCount >= 1) throw error;
          freshLoginRestartCount += 1;
          console.log("[auth-expired] Newly verified login state was rejected; restarting email login once.");
          client = null;
          web = null;
          codex = null;
          await transport.prepareProxy(proxyTemplate, `${chatgptBase}/`);
          continue;
        }""",
        """        } catch (error) {
          throw error;
        }""",
    )
    source = replace_exact(source, "    let freshLoginRestartCount = 0;\n", "")
    source = replace_exact(
        source,
        """run().catch((error) => {
  if (isProxyRiskControlError(error)) {
    console.error(`[proxy-risk-retry] ${String(error.message || "Proxy security check").slice(0, 320)}`);
  } else {
    console.error(`[error] ${error.message}`);
  }
  process.exitCode = 1;
});""",
        """run().catch((error) => {
  protocolDiagnostic.fail(error);
  process.exitCode = 1;
});""",
    )
    return source


def prepare_codex_runtime(root: Path, temporary: Path) -> Path:
    patched = codex_source((root / "src" / "protocol-login.mjs").read_text("utf-8"))
    staged = temporary / "codex-runtime"
    shutil.copytree(root / "src", staged / "src")
    if (root / "node_modules").is_dir():
        (staged / "node_modules").symlink_to((root / "node_modules").resolve(), target_is_directory=True)
    if (root / "LICENSE").is_file():
        shutil.copy2(root / "LICENSE", staged / "LICENSE")
    script = staged / "src" / "protocol-login.mjs"
    script.write_text(patched, encoding="utf-8")
    here = Path(__file__).resolve().parent
    shutil.copy2(here / "openai_codex_diagnostics.mjs", script.parent)
    shutil.copy2(here / "openai_codex_login.mjs", script.parent)
    return script


def read_protocol_diagnostic(path: Path, task_id: int) -> dict | None:
    try:
        if not path.exists() or path.is_symlink():
            return None
        fd = os.open(path, os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0))
        with os.fdopen(fd, "rb") as stream:
            if not stat.S_ISREG(os.fstat(stream.fileno()).st_mode):
                return None
            raw = stream.read(MAX_DIAGNOSTIC_BYTES + 1)
        if len(raw) > MAX_DIAGNOSTIC_BYTES:
            return None
        data = json.loads(raw.decode("utf-8"))
        if not isinstance(data, dict) or data.get("task_id") != task_id:
            return None
        return data
    except Exception:
        return None
