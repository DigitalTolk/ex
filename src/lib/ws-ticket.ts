import { apiFetch } from '@/lib/api';

// Ticket answer: the one-time ticket, and how long the socket it opens will
// live (absent from a server that predates session renewal).
export interface WSTicket {
  ticket: string;
  expiresIn?: number;
}

export interface MintedTicket {
  res: WSTicket | undefined;
  mintedAt: number;
}

// The server keeps a ticket for 30 seconds. One minted at startup is only
// used well inside that; past it a new one costs the usual round trip.
const PRIMED_TICKET_MAX_AGE_MS = 15_000;

export async function mintWSTicket(): Promise<MintedTicket> {
  const res = await apiFetch<WSTicket>('/api/v1/ws/ticket', { method: 'POST' });
  return { res, mintedAt: Date.now() };
}

let primed: Promise<MintedTicket | null> | null = null;

// primeWSTicket asks for the first socket's ticket along with the first data
// (lib/boot-prefetch), so the socket opens a round trip sooner and what
// happens between loading the lists and going live stays as short as before.
export function primeWSTicket(): void {
  primed = mintWSTicket().catch(() => null);
}

// dropPrimedWSTicket forgets it when the session ends: a ticket opens a
// socket for whoever asked for it.
export function dropPrimedWSTicket(): void {
  primed = null;
}

// takeWSTicket is the ticket to connect with: the primed one, once, while it
// is good, else a new one.
export async function takeWSTicket(): Promise<MintedTicket> {
  const waiting = primed;
  primed = null;
  const ticket = await waiting;
  if (ticket?.res?.ticket && Date.now() - ticket.mintedAt < PRIMED_TICKET_MAX_AGE_MS) return ticket;
  return mintWSTicket();
}
