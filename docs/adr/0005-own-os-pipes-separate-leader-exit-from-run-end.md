# Own the output pipes so leader exit and run end are separate events

The child gets `os.Pipe` ends instead of Go writers, so `cmd.Wait()` returns as soon as the leader exits, instead of also waiting for every descendant that still holds the pipe. Copying and draining the output belong to meeseeks and are capped by the termination deadline. One root cause had produced three bugs: a deadline that fell during the pipe drain failed a successful run, descendants lost their grace period, and the pipe wait ignored the `Shutdown` timeout.

**Considered Options**: keeping the `os/exec` writer and `WaitDelay` model; replacing the inner `io.Pipe` layer with `io.TeeReader`. That was rejected because closing the writers always gives the reader EOF, while closing a blocked OS read may never interrupt it on Windows.
