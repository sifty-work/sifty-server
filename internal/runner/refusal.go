package runner

import "time"

type Delayed interface{ RetryAt() time.Time }

type Single interface{ OnlyThisJob() bool }

type Terminal interface{ Final() bool }

type Explained interface{ Sentence() string }

type Awaiting interface{ WaitSentence() string }
