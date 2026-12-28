/**
 * Runtime URLs for the testing harness.
 * Rule §0.4: never read BUG, product source code, or client config endpoints.
 */
export interface HarnessConfig {
  appUrl: string;
  apiUrl: string;
  kitUrl: string;
  operatorKey: string;
}

export function loadConfig(): HarnessConfig {
  return {
    appUrl: process.env.APP_URL ?? 'http://localhost:5173',
    apiUrl: process.env.API_URL ?? 'http://localhost:8080',
    kitUrl: process.env.KIT_URL ?? 'http://localhost:4000',
    operatorKey: process.env.OPERATOR_KEY ?? '',
  };
}
