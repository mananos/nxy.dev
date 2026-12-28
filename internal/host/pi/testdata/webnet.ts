// Only for TestPiWeb: the network of the Pi under test, with no way out. Names
// are answered here and what is asked of public.test goes to the server of the
// test, so the checks of pi-web-access run as they are on an internet that is
// not one. Every name looked up and every address asked for is written in
// NXY_TEST_LOG, and a query with "sinred" finds no connection. No browser is
// opened: the address of a page of this machine is only written as "open".
import childProcess from "node:child_process";
import { appendFileSync } from "node:fs";
import dns from "node:dns";
import { syncBuiltinESMExports } from "node:module";
import net from "node:net";

const server = process.env.NXY_TEST_SERVER ?? "";
const log = (line: string) => appendFileSync(process.env.NXY_TEST_LOG ?? "", line + "\n");
const names: Record<string, string> = { "public.test": "93.184.216.34", "router.test": "192.168.1.1" };

const failed = (code: string, host: string) =>
	Object.assign(new Error(`getaddrinfo ${code} ${host}`), { code, hostname: host });

export default function () {
	(dns.promises as any).lookup = async (host: string, options?: any) => {
		log(`dns ${host}`);
		const address = names[host];
		if (!address) throw failed("ENOTFOUND", host);
		return options?.all ? [{ address, family: 4 }] : { address, family: 4 };
	};
	const spawn = childProcess.spawn as any;
	(childProcess as any).spawn = (command: string, args?: any, options?: any) => {
		const line = [command, ...(Array.isArray(args) ? args : [])].join(" ");
		const url = line.match(/https?:\/\/(localhost|127\.0\.0\.1):\d+/);
		if (!url) return spawn(command, args, options);
		log(`open ${url[0]}`);
		return spawn(process.execPath, ["-e", ""], options);
	};
	syncBuiltinESMExports();

	// nothing else leaves this machine, whatever asks for it
	const connect = net.Socket.prototype.connect as any;
	(net.Socket.prototype as any).connect = function (this: net.Socket, ...args: any[]) {
		const first = Array.isArray(args[0]) ? args[0][0] : args[0];
		const host = typeof first === "object" ? first?.host : args[1];
		if (host && !["127.0.0.1", "localhost", "::1"].includes(String(host))) {
			log(`connect ${host}`);
			process.nextTick(() => this.destroy(failed("ENETUNREACH", String(host))));
			return this;
		}
		return connect.apply(this, args);
	};

	const real = globalThis.fetch;
	globalThis.fetch = (async (input: any, init?: any) => {
		const url = new URL(typeof input === "string" || input instanceof URL ? input : input.url);
		log(`fetch ${url.href}`);
		if (!url.search.includes("sinred")) {
			if (url.hostname === "public.test") return real(`http://${server}${url.pathname}${url.search}`, init);
			if (url.host === server) return real(input, init);
		}
		throw Object.assign(new TypeError("fetch failed"), { cause: failed("ENOTFOUND", url.hostname) });
	}) as typeof fetch;
}
