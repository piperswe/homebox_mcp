import { randomBytes } from "node:crypto";
import type { OAuthRegisteredClientsStore } from "@modelcontextprotocol/sdk/server/auth/clients.js";
import {
  InvalidClientMetadataError,
  InvalidGrantError,
  InvalidTargetError,
  InvalidTokenError,
} from "@modelcontextprotocol/sdk/server/auth/errors.js";
import type { OAuthServerProvider } from "@modelcontextprotocol/sdk/server/auth/provider.js";
import type { AuthInfo } from "@modelcontextprotocol/sdk/server/auth/types.js";
import type { OAuthClientInformationFull, OAuthTokens } from "@modelcontextprotocol/sdk/shared/auth.js";
import { renderLoginPage } from "./login.js";
import { deriveKey, mac, sign, verify } from "./tokens.js";

const CODE_TTL_MS = 5 * 60 * 1000;
const SIGN_IN_TTL_SECONDS = 10 * 60;
const ACCESS_TTL_SECONDS = 60 * 60;
const REFRESH_TTL_SECONDS = 30 * 24 * 60 * 60;
// A client_id carries its own registration and travels in URLs, so keep it small.
const MAX_REDIRECT_URIS = 5;
const MAX_REDIRECT_URI_LENGTH = 512;
const MAX_CLIENT_NAME_LENGTH = 100;
const LOOPBACK_HOSTS = new Set(["localhost", "127.0.0.1", "[::1]"]);

export interface PendingRequest {
  clientId: string;
  redirectUri: string;
  codeChallenge: string;
  resource: string;
  state?: string;
}

interface ClientData {
  redirect_uris: string[];
  client_name?: string;
  token_endpoint_auth_method?: string;
}

interface Grant {
  /** Hash of the client_id, which is itself too long to repeat in every token. */
  client: string;
  resource: string;
}

export interface HomeboxOAuthProvider extends OAuthServerProvider {
  issueCode(request: PendingRequest): string;
}

function assertAllowedMetadata(client: ClientData): void {
  const { redirect_uris: uris, client_name: name } = client;
  if (uris.length < 1 || uris.length > MAX_REDIRECT_URIS) {
    throw new InvalidClientMetadataError(`redirect_uris must list 1 to ${MAX_REDIRECT_URIS} URIs`);
  }
  for (const uri of uris) {
    const url = new URL(uri);
    const secure = url.protocol === "https:" || (url.protocol === "http:" && LOOPBACK_HOSTS.has(url.hostname));
    if (!secure || uri.length > MAX_REDIRECT_URI_LENGTH) {
      throw new InvalidClientMetadataError("redirect_uris must be short HTTPS or loopback URLs");
    }
  }
  if (name && name.length > MAX_CLIENT_NAME_LENGTH) {
    throw new InvalidClientMetadataError(`client_name must be at most ${MAX_CLIENT_NAME_LENGTH} characters`);
  }
}

/** An OAuth authorization server that stores nothing: registrations and tokens
 * are signed with a key derived from `secret`. Only unredeemed authorization
 * codes are held in memory. */
export function createOAuthProvider({ secret, resource }: { secret: string; resource: URL }): HomeboxOAuthProvider {
  const key = deriveKey(secret);
  const codes = new Map<string, PendingRequest & { expiresAt: number }>();

  const clientSecret = (clientId: string) => mac(`client secret ${clientId}`, key);
  const clientHash = (client: OAuthClientInformationFull) => mac(client.client_id, key);

  function clientInfo(clientId: string, data: ClientData): OAuthClientInformationFull {
    const confidential = data.token_endpoint_auth_method !== "none";
    return {
      redirect_uris: data.redirect_uris,
      client_name: data.client_name,
      token_endpoint_auth_method: data.token_endpoint_auth_method,
      client_id: clientId,
      ...(confidential ? { client_secret: clientSecret(clientId), client_secret_expires_at: 0 } : {}),
    };
  }

  const clientsStore: OAuthRegisteredClientsStore = {
    getClient(clientId) {
      const data = verify<ClientData>("client", clientId, key);
      return data && clientInfo(clientId, data);
    },
    registerClient(metadata) {
      assertAllowedMetadata(metadata);
      // The SDK's token endpoint reads client credentials from the body only,
      // so a confidential client must be told to send them there.
      const authMethod = metadata.token_endpoint_auth_method === "none" ? "none" : "client_secret_post";
      const data: ClientData = {
        redirect_uris: metadata.redirect_uris,
        client_name: metadata.client_name,
        token_endpoint_auth_method: authMethod,
      };
      const clientId = sign("client", data, key);
      return { ...metadata, ...clientInfo(clientId, data) };
    },
  };

  function findCode(client: OAuthClientInformationFull, code: string) {
    const entry = codes.get(code);
    if (!entry || entry.clientId !== client.client_id || entry.expiresAt <= Date.now()) {
      throw new InvalidGrantError("Invalid or expired authorization code");
    }
    return entry;
  }

  function issueTokens(grant: Grant): OAuthTokens {
    const id = () => randomBytes(12).toString("base64url");
    return {
      token_type: "Bearer",
      access_token: sign("access", { ...grant, id: id() }, key, ACCESS_TTL_SECONDS),
      expires_in: ACCESS_TTL_SECONDS,
      refresh_token: sign("refresh", { ...grant, id: id() }, key, REFRESH_TTL_SECONDS),
    };
  }

  function assertResource(requested: URL | undefined): void {
    if (requested && requested.href !== resource.href) {
      throw new InvalidGrantError("Unknown resource");
    }
  }

  return {
    clientsStore,

    async authorize(client, params, res) {
      if (params.resource && params.resource.href !== resource.href) {
        throw new InvalidTargetError("Unknown resource");
      }
      const pending: PendingRequest = {
        clientId: client.client_id,
        redirectUri: params.redirectUri,
        codeChallenge: params.codeChallenge,
        resource: resource.href,
        state: params.state,
      };
      renderLoginPage(res, {
        request: sign("request", pending, key, SIGN_IN_TTL_SECONDS),
        clientName: client.client_name,
        redirectHost: new URL(params.redirectUri).host,
      });
    },

    issueCode(request) {
      for (const [code, entry] of codes) {
        if (entry.expiresAt <= Date.now()) codes.delete(code);
      }
      const code = randomBytes(32).toString("base64url");
      codes.set(code, { ...request, expiresAt: Date.now() + CODE_TTL_MS });
      return code;
    },

    async challengeForAuthorizationCode(client, code) {
      return findCode(client, code).codeChallenge;
    },

    async exchangeAuthorizationCode(client, code, _codeVerifier, redirectUri, requested) {
      const entry = findCode(client, code);
      if (redirectUri !== undefined && redirectUri !== entry.redirectUri) {
        throw new InvalidGrantError("redirect_uri does not match the authorization request");
      }
      assertResource(requested);
      codes.delete(code);
      return issueTokens({ client: clientHash(client), resource: entry.resource });
    },

    async exchangeRefreshToken(client, refreshToken, _scopes, requested) {
      const grant = verify<Grant>("refresh", refreshToken, key);
      if (!grant || grant.client !== clientHash(client) || grant.resource !== resource.href) {
        throw new InvalidGrantError("Invalid or expired refresh token");
      }
      assertResource(requested);
      return issueTokens({ client: grant.client, resource: grant.resource });
    },

    async verifyAccessToken(token): Promise<AuthInfo> {
      const grant = verify<Grant>("access", token, key);
      if (!grant || grant.resource !== resource.href) {
        throw new InvalidTokenError("Invalid or expired access token");
      }
      return { token, clientId: grant.client, scopes: [], expiresAt: grant.exp, resource };
    },
  };
}
