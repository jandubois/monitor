package cmd

import (
	"bytes"
	"fmt"
	"os"
)

const maxLogSize = 10 << 20

// rotateLog limits the size of the log at path. If the log is larger than limit
// bytes, rotateLog saves its last lines, up to limit bytes, in a file with ".1"
// added to the name, and then empties the log. It doesn't touch the log unless
// output, the stderr of this process, is that log. So a watcher started by hand
// leaves the LaunchAgent's log alone.
func rotateLog(path string, output *os.File, limit int64) error {
	outputInfo, err := output.Stat()
	if err != nil {
		return fmt.Errorf("check stderr: %w", err)
	}
	info, err := os.Stat(path)
	if err != nil || !os.SameFile(info, outputInfo) || info.Size() <= limit {
		return nil
	}

	log, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open log: %w", err)
	}
	defer log.Close()

	// Also read the byte before the last limit bytes. If it is a newline, the last
	// limit bytes start with a complete line, and the cut below keeps all of them.
	end := make([]byte, limit+1)
	if _, err := log.ReadAt(end, info.Size()-limit-1); err != nil {
		return fmt.Errorf("read log: %w", err)
	}
	end = end[bytes.IndexByte(end, '\n')+1:]

	saved := path + ".1"
	temporary := saved + ".tmp"
	if err := os.WriteFile(temporary, end, info.Mode().Perm()); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("save end of log: %w", err)
	}
	if err := os.Rename(temporary, saved); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("save end of log: %w", err)
	}

	// Lines written since the Stat call above are lost, which is acceptable.
	// launchd opens the log in append mode, so the next line goes to the start of
	// the emptied file.
	if err := os.Truncate(path, 0); err != nil {
		return fmt.Errorf("empty log: %w", err)
	}
	return nil
}
