# Keep your data on your network

[Documentation map](../../README.md#where-to-start)

Run cerne so that your documentation and the prompts cerne sends stay on machines you control. Everything cerne sends, and where it goes: [Where your data goes](../reference/where-your-data-goes.md).

1. Put the backend on a git server you host: follow [Set up a backend](set-up-a-backend.md) with that server's address.
2. Keep the prompts of `cerne ask`, `compile` and the chat inside your network, with one of the two:
   - Let the agent you already run answer them:

     ```bash
     cerne settings set llm.mode delegation --scope host
     ```

   - Or send them to a model you host behind an OpenAI-compatible endpoint, such as a local Ollama:

     ```bash
     cerne settings set llm.mode byo-key --scope host
     cerne settings set llm.provider compatible --scope host
     cerne settings set llm.base_url http://localhost:11434/v1 --scope host
     ```

3. Stop the dashboard from asking GitHub for new releases:

   ```bash
   cerne settings set ui.update_check false --scope host
   ```

   To update, set `CERNE_BASE_URL` to a copy of the releases inside your network before you run `cerne update`.
4. Leave the tracker mirror, the telemetry and the webhooks off, as they come, or point them at hosts inside your network.
5. Use an agent whose model runs where you allow it to. cerne does not change what your agent sends to its own model provider.
