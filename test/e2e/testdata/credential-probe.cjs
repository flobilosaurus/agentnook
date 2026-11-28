const { writeFileSync } = require("node:fs");
const { get } = require("node:https");

const placeholder = process.env.AGENTNOOK_E2E_CREDENTIAL;
if (!/^SMOL_PLACEHOLDER_SMOKE_[0-9A-Fa-f]+$/.test(placeholder)) {
  throw new Error("expected a credential placeholder in the guest environment");
}

function status(headers) {
  return new Promise((resolve, reject) => {
    get(process.argv[2], { headers, signal: AbortSignal.timeout(20_000) }, (response) => {
      response.on("error", reject);
      response.on("end", () => resolve(response.statusCode));
      response.resume();
    }).on("error", reject);
  });
}

(async () => {
  const anonymous = await status({});
  const authenticated = await status({ Authorization: `Basic ${placeholder}` });
  writeFileSync("/workspace/.agentnook-credential-result.json", JSON.stringify({ anonymous, authenticated }));
  console.log("credential-probe=<done>");
})().catch((error) => {
  console.error(error);
  process.exitCode = 1;
});
