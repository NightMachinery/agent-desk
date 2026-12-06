// A desk that restarts (an upgrade) drops its uploads for a few seconds;
// the recording goes on (the server resumes it, voice.go resumeVoice), so a
// chunk or the finish that fails that way is sent again, for up to RETRY_FOR
// ms, while the microphone keeps queueing audio (up to 128 chunks, 32 s).
const RETRY_FOR = 30000;
/** A failure a restart causes: no answer, or the proxy's 502/503/504. */
export const transient = (err) => !err?.status || [502, 503, 504].includes(err.status);
export async function retrying(send, wait = (ms) => new Promise((r) => setTimeout(r, ms)), now = () => Date.now()) {
  const until = now() + RETRY_FOR;
  for (let delay = 250; ; delay = Math.min(delay * 2, 2000)) {
    try {
      return await send();
    } catch (err) {
      if (!transient(err) || now() + delay > until) throw err;
      await wait(delay);
    }
  }
}
