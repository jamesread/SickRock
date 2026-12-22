// Runs first in every sandbox. It reads one line of JSON describing the script, runs the script and
// writes messages to the host, one line of JSON each. Nothing here is a security boundary: a script
// may break all of it, and can still only send the host messages that the host checks.
(() => {
  const { in: input, out, exit } = std
  const { parse, stringify } = JSON
  for (const name of ['std', 'os', 'bjson', 'scriptArgs', 'execArgv', 'argv0', 'navigator', 'gc']) delete globalThis[name]

  const send = (message) => {
    out.puts(stringify(message) + '\n')
    out.flush()
  }
  const text = (v) => {
    if (typeof v === 'string') return v
    if (v instanceof Error) return String(v)
    try {
      return stringify(v) ?? String(v)
    } catch {
      return String(v)
    }
  }
  const log = (...args) => send({ log: args.map(text).join(' ') })
  globalThis.console = { log, info: log, warn: log, error: log, debug: log }
  globalThis.print = log

  const { code, spec, denied } = parse(input.getline())
  if (spec) {
    for (const name of Object.keys(spec)) spec[name].allowed = !denied.includes(name)
    globalThis.spec = spec
  } else {
    const call = async (method, params = {}) => {
      send({ call: method, params })
      const reply = parse(input.getline())
      if (reply.error) throw new Error(reply.error)
      return reply.result
    }
    globalThis.sickrock = new Proxy({}, {
      get: (_, name) => (typeof name === 'string' && name !== 'then' ? (params) => call(name, params) : undefined),
    })
  }

  const compile = () => {
    const evaluate = globalThis.eval
    try {
      return evaluate(`(${code}\n)`)
    } catch (e) {
      if (!(e instanceof SyntaxError)) throw e
      return evaluate(`(async () => {${code}\n})`)
    }
  }
  const main = async () => {
    const program = compile()
    return typeof program === 'function' ? program() : program
  }
  main().then(
    (result) => send({ done: true, result: result === undefined ? null : result }),
  ).catch(
    (e) => send({ done: true, error: e instanceof Error ? `${e}\n${e.stack ?? ''}`.trim() : `thrown: ${text(e)}` }),
  ).then(() => exit(0))
})()
