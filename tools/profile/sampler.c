// A sampling profiler for machines where perf is not allowed. Loaded with LD_PRELOAD, it interrupts the
// process after each millisecond of processor time and writes down where it was, and who called it.
// See profile.py. With SAMPLES_WHEN_RAISED there is no timer: only when the program raises SIGPROF itself.
#define _GNU_SOURCE
#include <fcntl.h>
#include <link.h>
#include <signal.h>
#include <stdatomic.h>
#include <stdint.h>
#include <stdlib.h>
#include <sys/mman.h>
#include <sys/time.h>
#include <sys/uio.h>
#include <ucontext.h>
#include <unistd.h>

enum { WORDS = 1 << 26, DEEPEST = 2000 };
// buffer[0]: words in use, [1] and [2]: where the program's code is. Then for each sample the number of
// addresses, and the addresses: the function that ran, who called it, and so on.
static uint64_t *buffer;

static void sample(int sig, siginfo_t *info, void *context) {
  (void)sig, (void)info;
  ucontext_t *c = context;
  uint64_t stack[DEEPEST];
  uint64_t frame = c->uc_mcontext.gregs[REG_RBP], last = c->uc_mcontext.gregs[REG_RSP] - 8;
  int n = 0;
  stack[n++] = c->uc_mcontext.gregs[REG_RIP];
  // Blood keeps frame pointers: at [rbp] the caller's rbp, after it the address to return to. The C library
  // doesn't, so rbp may have something else, and the read must not fail.
  uint64_t pair[2];
  while (n < DEEPEST && frame > last && frame - last < 1 << 24 && frame % 8 == 0) {
    struct iovec to = {pair, 16}, from = {(void *)frame, 16};
    if (n == 1 ? process_vm_readv(getpid(), &to, 1, &from, 1, 0) != 16 : 0) break;
    if (n > 1) pair[0] = ((uint64_t *)frame)[0], pair[1] = ((uint64_t *)frame)[1];
    if (pair[1] < buffer[1] || pair[1] >= buffer[2]) break;
    stack[n++] = pair[1];
    last = frame;
    frame = pair[0];
  }
  uint64_t at = atomic_fetch_add((_Atomic uint64_t *)buffer, n + 1);
  if (at + n + 1 > WORDS) return;
  buffer[at] = n;
  for (int i = 0; i < n; i++) buffer[at + 1 + i] = stack[i];
}

static int find(struct dl_phdr_info *info, size_t size, void *data) {
  (void)size, (void)data;
  buffer[1] = info->dlpi_addr;
  for (int i = 0; i < info->dlpi_phnum; i++) {
    const ElfW(Phdr) *p = &info->dlpi_phdr[i];
    if (p->p_type == PT_LOAD && (p->p_flags & PF_X)) buffer[2] = info->dlpi_addr + p->p_vaddr + p->p_memsz;
  }
  return 1; // the first one is the program
}

__attribute__((constructor)) static void start(void) {
  const char *file = getenv("SAMPLES");
  if (!file) return;
  int fd = open(file, O_RDWR | O_CREAT | O_TRUNC, 0644);
  size_t bytes = (size_t)WORDS * 8;
  if (fd < 0 || ftruncate(fd, bytes) != 0) return;
  buffer = mmap(0, bytes, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
  close(fd);
  if (buffer == MAP_FAILED) return;
  unsetenv("SAMPLES");
  buffer[0] = 3;
  dl_iterate_phdr(find, 0);
  struct sigaction action = {.sa_sigaction = sample, .sa_flags = SA_SIGINFO | SA_RESTART | SA_ONSTACK};
  sigaction(SIGPROF, &action, 0);
  if (getenv("SAMPLES_WHEN_RAISED")) return;
  struct itimerval each = {{0, 1000}, {0, 1000}};
  setitimer(ITIMER_PROF, &each, 0);
}
