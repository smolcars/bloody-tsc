// A sampling profiler for machines where perf is not allowed. Loaded with LD_PRELOAD, it interrupts the
// process after each millisecond of processor time and writes down where it was, and who called it.
// See profile.py.
#define _GNU_SOURCE
#include <fcntl.h>
#include <link.h>
#include <signal.h>
#include <stdatomic.h>
#include <stdint.h>
#include <stdlib.h>
#include <sys/mman.h>
#include <sys/time.h>
#include <ucontext.h>
#include <unistd.h>

enum { WORDS = 16, MOST = 1 << 20 };
static uint64_t *buffer; // buffer[0]: count, buffer[1]: where the program is loaded, then WORDS for each sample

static void sample(int sig, siginfo_t *info, void *context) {
  (void)sig, (void)info;
  ucontext_t *c = context;
  uint64_t at = atomic_fetch_add((_Atomic uint64_t *)buffer, 1);
  if (at >= MOST) return;
  uint64_t *out = buffer + WORDS * (at + 1);
  out[0] = c->uc_mcontext.gregs[REG_RIP];
  // Words near the top of the stack. Those that are code addresses are return addresses, most likely.
  uint64_t sp = c->uc_mcontext.gregs[REG_RSP], low = buffer[1], high = buffer[2];
  int n = 1;
  for (uint64_t *p = (uint64_t *)sp; n < WORDS && p < (uint64_t *)sp + 400; p++) {
    if (((uintptr_t)p & 4095) == 0 && n > 8) break;
    if (*p >= low && *p < high) out[n++] = *p;
  }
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
  size_t bytes = (size_t)WORDS * 8 * (MOST + 1);
  if (fd < 0 || ftruncate(fd, bytes) != 0) return;
  buffer = mmap(0, bytes, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
  close(fd);
  if (buffer == MAP_FAILED) return;
  unsetenv("SAMPLES");
  dl_iterate_phdr(find, 0);
  struct sigaction action = {.sa_sigaction = sample, .sa_flags = SA_SIGINFO | SA_RESTART | SA_ONSTACK};
  sigaction(SIGPROF, &action, 0);
  struct itimerval each = {{0, 1000}, {0, 1000}};
  setitimer(ITIMER_PROF, &each, 0);
}
