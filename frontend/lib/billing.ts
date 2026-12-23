import { apiFetch } from "./api";

export interface LedgerEntry {
  id: string;
  amount: number;
  reason: string;
  created_at: string;
}

export interface CreditsResponse {
  balance: number;
  ledger: LedgerEntry[];
}

export interface InvoiceItem {
  id: string;
  provider: string;
  amount: number;
  currency: string;
  status: string;
  created_at: string;
}

export interface InvoicesResponse {
  invoices: InvoiceItem[];
}

export interface CheckoutSessionResponse {
  checkout_url: string;
  session_id: string;
  provider?: string;
  credits?: number;
  price_cents?: number;
  currency?: string;
  key_id?: string;
}

export interface CreditPackageOption {
  id: "basic" | "pro" | "premium";
  name: string;
  credits: number;
  priceCents: number;
  currency: string;
  description: string;
  highlight?: boolean;
}

// Mirrors backend/internal/services/billing_service.go creditPackages.
export const CREDIT_PACKAGES: CreditPackageOption[] = [
  {
    id: "basic",
    name: "Starter Pack",
    credits: 100,
    priceCents: 990,
    currency: "usd",
    description: "Great for trying ideas and short social clips.",
  },
  {
    id: "pro",
    name: "Creator Pack",
    credits: 500,
    priceCents: 3990,
    currency: "usd",
    description: "Best value for regular creators and marketers.",
    highlight: true,
  },
  {
    id: "premium",
    name: "Studio Pack",
    credits: 1200,
    priceCents: 8990,
    currency: "usd",
    description: "High-volume credit bundle for teams and campaigns.",
  },
];

export function formatMoney(amountMinorUnits: number, currency = "usd"): string {
  try {
    return new Intl.NumberFormat(undefined, {
      style: "currency",
      currency: currency.toUpperCase(),
    }).format(amountMinorUnits / 100);
  } catch {
    return `${(amountMinorUnits / 100).toFixed(2)} ${currency.toUpperCase()}`;
  }
}

export async function fetchCredits(token: string): Promise<CreditsResponse> {
  return apiFetch<CreditsResponse>("/user/credits", {}, token);
}

export async function fetchInvoices(token: string): Promise<InvoicesResponse> {
  return apiFetch<InvoicesResponse>("/user/invoices", {}, token);
}

export async function createCheckoutSession(
  token: string,
  packageId: CreditPackageOption["id"]
): Promise<CheckoutSessionResponse> {
  return apiFetch<CheckoutSessionResponse>(
    "/credit-packages",
    {
      method: "POST",
      body: JSON.stringify({ package_id: packageId }),
    },
    token
  );
}

export async function requestPasswordReset(
  email: string
): Promise<{ message: string }> {
  return apiFetch<{ message: string }>("/auth/reset-password", {
    method: "POST",
    body: JSON.stringify({ email }),
  });
}
