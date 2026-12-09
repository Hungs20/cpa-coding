const MC_AUTH_KEY = 'cli-proxy-auth';
const ENC_PREFIX = 'enc::v2::';
const SECRET_SALT = 'cli-proxy-api-webui::secure-storage';
const OWN_KEY_STORAGE = 'cpa-coding.management-key';

export function getStoredManagementKey(): string {
  try {
    return localStorage.getItem(OWN_KEY_STORAGE) ?? '';
  } catch {
    return '';
  }
}

export function storeManagementKey(key: string): void {
  try {
    if (key.trim()) {
      localStorage.setItem(OWN_KEY_STORAGE, key.trim());
    } else {
      localStorage.removeItem(OWN_KEY_STORAGE);
    }
  } catch {
    // storage unavailable
  }
}

function xorDeobfuscate(payload: string): string {
  const host = window.location.host;
  const keyBytes = new TextEncoder().encode(`${SECRET_SALT}|${host}`);
  const b64 = payload.slice(ENC_PREFIX.length);
  const bin = atob(b64);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) {
    out[i] = bin.charCodeAt(i) ^ keyBytes[i % keyBytes.length];
  }
  return new TextDecoder().decode(out);
}

function fromManagementCenter(): string {
  try {
    const raw = localStorage.getItem(MC_AUTH_KEY) ?? '';
    if (!raw.startsWith(ENC_PREFIX)) return '';
    const parsed = JSON.parse(xorDeobfuscate(raw)) as {
      state?: { rememberPassword?: boolean; managementKey?: string };
    };
    if (parsed?.state?.rememberPassword && typeof parsed.state.managementKey === 'string') {
      return parsed.state.managementKey;
    }
  } catch {
    // ignore cross-origin or malformed auth
  }
  return '';
}

export function resolveManagementKey(): string {
  return getStoredManagementKey() || fromManagementCenter();
}
