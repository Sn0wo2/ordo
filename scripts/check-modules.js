const { readFileSync } = require("node:fs")

const root = "github.com/Sn0wo2/ordo"
const modules = ["format/ini", "format/toml", "format/yaml"]

const tag = process.argv[2] ?? process.env.GITHUB_REF_NAME
if (!tag?.startsWith("v")) throw new Error("A root module version such as v0.2.0 is required")
const escape = (value) => value.replace(/[.*+?^$\{\}()|[\]\\]/g, "\\$&")

for (const module of modules) {
  const file = `${module}/go.mod`
  const contents = readFileSync(file, "utf8")
  const required = contents.match(new RegExp(`^\\s*${escape(root)} (v\\S+)`, "m"))?.[1]
  if (required !== tag) {
    throw new Error(`${file} requires ordo ${required ?? "(none)"}, expected ${tag}; run go mod edit -require=${root}@${tag} there`)
  }
  if (!contents.includes(`replace ${root} => ../..`)) {
    throw new Error(`${file} is missing the local replacement for ${root}`)
  }
  console.log(`${module}: ${tag}`)
}
