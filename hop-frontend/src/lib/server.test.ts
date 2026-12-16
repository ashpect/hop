// The caution before Change server: plain http beyond this computer and a home network.
import { describe, expect, it } from "vitest";
import { CAUTION, caution } from "./server";

describe("the caution", () => {
  it("is said for plain http to a public address", () => {
    for (const a of ["http://hop.example.com", "http://203.0.113.7:3931", "http://172.32.0.1:3931", "http://192.169.0.1", " http://homeserver:3931 "])
      expect(caution(a), a).toBe(CAUTION);
  });
  it("is not said on this computer or a home network", () => {
    for (const a of ["http://127.0.0.1:3931", "http://localhost:3931", "http://maya-mac.local:3931", "http://MAYA-MAC.LOCAL",
      "http://10.0.0.5:3931", "http://172.16.0.1", "http://172.31.255.254", "http://192.168.1.20:3931", "http://[::1]:3931"])
      expect(caution(a), a).toBe("");
  });
  it("is not said for https, nor for what is no address", () => {
    for (const a of ["https://hop.example.com", "https://203.0.113.7", "", "192.168.1.20:3931", "ftp://hop.example.com"])
      expect(caution(a), a).toBe("");
  });
});
