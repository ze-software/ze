/*
 * The tests of memlib.c. `./le build memory-library check` compiles this file
 * with zig cc as a program and, once for each -DPART=<n>, as a shared library
 * (compile.go, checkParts). On Linux it runs:
 *
 *     check <memlib.so> <folder of the shared libraries> <empty work folder>
 *
 * Each test starts this same program again, the way Ze starts a program from
 * memory: the program, the library and a few files go into sealed memory files,
 * the table goes to number 1000, and the loader of the host gets the library
 * with --preload. The first argument of that second start names what it does.
 */

#ifdef PART

/*
 * The shared libraries:
 *
 *     plugin.so                  needs nothing
 *     module.so    -> outer.so -> inner.so
 *     broken.so    -> inner.so, and uses a function that exists nowhere
 *     unlucky.so   -> broken.so
 *
 * A constructor and a destructor add a line to the variable ZE_CHECK_ORDER of the
 * environment, so a test reads when and in which order they ran.
 */
#define _GNU_SOURCE
#include <stdio.h>
#include <stdlib.h>

#define PLUGIN 1
#define INNER 2
#define OUTER 3
#define MODULE 4
#define BROKEN 5
#define UNLUCKY 6

int ze_check_inner (void);
int ze_check_outer (void);
int ze_check_broken (void);
int ze_check_absent (void);
int ze_memory_plugin (void);

__attribute__ ((used)) static void note (const char *what)
{
  char order[4096];
  const char *before = getenv ("ZE_CHECK_ORDER");
  if (!before)
    return; /* a test that does not ask */
  snprintf (order, sizeof order, "%s %s", before, what);
  setenv ("ZE_CHECK_ORDER", order, 1);
}

#define NOTED(NAME)                                                                                \
  __attribute__ ((constructor)) static void begin (void) { note ("+" NAME); }                      \
  __attribute__ ((destructor)) static void end (void) { note ("-" NAME); }

#if PART == PLUGIN
int ze_memory_plugin (void) { return 42; }
#elif PART == INNER
NOTED ("inner")
int ze_check_inner (void) { return 1; }
#elif PART == OUTER
NOTED ("outer")
int ze_check_outer (void) { return 10 + ze_check_inner (); }
#elif PART == MODULE
NOTED ("module")
int ze_memory_plugin (void) { return 100 + ze_check_outer (); }
#elif PART == BROKEN
NOTED ("broken")
int ze_check_broken (void) { return ze_check_inner () + ze_check_absent (); }
#elif PART == UNLUCKY
NOTED ("unlucky")
int ze_memory_plugin (void) { return ze_check_broken (); }
#endif

#else

#define _GNU_SOURCE
#include <dirent.h>
#include <dlfcn.h>
#include <errno.h>
#include <fcntl.h>
#include <limits.h>
#include <pthread.h>
#include <signal.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <unistd.h>

#if defined(__x86_64__)
#define LOADER "/lib64/ld-linux-x86-64.so.2"
#elif defined(__aarch64__)
#define LOADER "/lib/ld-linux-aarch64.so.1"
#endif

#ifndef MFD_EXEC
#define MFD_EXEC 0x0010U
#endif

#define TABLE_FD 1000
#define SEALS (F_SEAL_SEAL | F_SEAL_SHRINK | F_SEAL_GROW | F_SEAL_WRITE)
#define SELF "/ze-memory/bin/check"
#define PLUGINS "/ze-memory/lib/plugins"
#define WRAPPER "/ze-memory/lib/wrapper.so"
#define PARTS "/ze-memory/parts"

/* Names of 249 bytes, which is all Linux takes for a memory file, and of 250. */
#define X10 "xxxxxxxxxx"
#define X60 X10 X10 X10 X10 X10 X10
#define LONGEST "long/" X60 X60 X60 X60 "last"
#define TOO_LONG LONGEST "x"

/* A line of the table with one need more than a file may have. */
#define N8 " 9 9 9 9 9 9 9 9"
#define N65 N8 N8 N8 N8 N8 N8 N8 N8 " 9"

extern char *__realpath_chk (const char *, char *, size_t);

static int faults;

static void fault (int line, const char *format, ...)
{
  va_list more;
  faults++;
  printf ("  check.c:%d: ", line);
  va_start (more, format);
  vprintf (format, more);
  va_end (more);
  printf ("\n");
}

#define CHECK(HOLDS)                                                                               \
  do                                                                                               \
    {                                                                                              \
      errno = 0;                                                                                   \
      if (!(HOLDS))                                                                                \
        fault (__LINE__, "%s does not hold (errno %d)", #HOLDS, errno);                            \
    }                                                                                              \
  while (0)

/* The call answers ANSWER and leaves ERROR in errno. */
#define FAILS(CALL, ANSWER, ERROR)                                                                 \
  do                                                                                               \
    {                                                                                              \
      errno = 0;                                                                                   \
      int same = (CALL) == (ANSWER);                                                               \
      int got = errno;                                                                             \
      if (!same || got != (ERROR))                                                                 \
        fault (__LINE__, "%s: want a failure with errno %d, got errno %d", #CALL, ERROR, got);     \
    }                                                                                              \
  while (0)

/* --- Inside the started program: TestLibraryAnswersEachCall ----------------- */

static int holds (int number, const char *want)
{
  char text[64] = { 0 };
  if (number < 0)
    return 0;
  ssize_t size = read (number, text, sizeof text - 1);
  close (number);
  return size == (ssize_t) strlen (want) && !strcmp (text, want);
}

static int stream_holds (FILE *stream, const char *want)
{
  char text[64] = { 0 };
  if (!stream)
    return 0;
  size_t size = fread (text, 1, sizeof text - 1, stream);
  fclose (stream);
  return size == strlen (want) && !strcmp (text, want);
}

/* Counts the entries of a folder and marks which of names it met. */
static int entries (DIR *folder, int wide, const char *const *names, int *met)
{
  int count = 0;
  for (;;)
    {
      const char *name;
      int type;
      if (wide)
        {
          struct dirent64 *entry = readdir64 (folder);
          if (!entry)
            return count;
          name = entry->d_name;
          type = entry->d_type;
        }
      else
        {
          struct dirent *entry = readdir (folder);
          if (!entry)
            return count;
          name = entry->d_name;
          type = entry->d_type;
        }
      count++;
      for (int i = 0; names[i]; i++)
        if (!strcmp (names[i], name) && type == DT_REG)
          met[i]++;
    }
}

static const char *const plugins[] = { "one.so", "two.so", "loadable.so", NULL };

static void check_folders (void)
{
  int met[3] = { 0 };
  DIR *folder = opendir (PLUGINS);
  CHECK (folder != NULL);
  if (!folder)
    return;
  CHECK (entries (folder, 0, plugins, met) == 3);
  CHECK (met[0] == 1 && met[1] == 1 && met[2] == 1);
  CHECK (readdir (folder) == NULL && errno == 0);
  rewinddir (folder);
  CHECK (entries (folder, 1, plugins, met) == 3);
  CHECK (met[0] == 2 && met[1] == 2 && met[2] == 2);
  FAILS (dirfd (folder), -1, ENOTSUP);
  CHECK (closedir (folder) == 0);
  FAILS (closedir (folder), -1, EBADF);

  /* Only the files of a folder are listed, and not the folder below it. */
  static const char *const top[] = { "top.so", "wrapper.so", NULL };
  int met_top[2] = { 0 };
  folder = opendir ("/ze-memory/lib/");
  CHECK (folder && entries (folder, 0, top, met_top) == 2 && met_top[0] == 1 && met_top[1] == 1);
  if (folder)
    closedir (folder);

  FAILS (opendir ("/ze-memory/lib/absent"), NULL, ENOENT);
  FAILS (opendir ("/ze-memory/lib/plug"), NULL, ENOENT);
  FAILS (opendir (PLUGINS "/one.so"), NULL, ENOTDIR);

  folder = opendir (".");
  CHECK (folder && dirfd (folder) >= 0);
  static const char *const outside[] = { "outside", NULL };
  int met_outside[1] = { 0 };
  CHECK (folder && entries (folder, 0, outside, met_outside) >= 3 && met_outside[0] == 1);
  if (folder)
    {
      rewinddir (folder);
      CHECK (entries (folder, 1, outside, met_outside) >= 3 && met_outside[0] == 2);
      CHECK (closedir (folder) == 0);
    }
}

#define CHECK_FACTS(CALL, STRUCT)                                                                  \
  do                                                                                               \
    {                                                                                              \
      struct STRUCT facts;                                                                         \
      CHECK (CALL (PLUGINS "/one.so", &facts) == 0 && S_ISREG (facts.st_mode)                      \
             && facts.st_size == 3);                                                               \
      CHECK (CALL (PLUGINS, &facts) == 0 && S_ISDIR (facts.st_mode));                              \
      CHECK (CALL ("/ze-memory", &facts) == 0 && S_ISDIR (facts.st_mode));                         \
      FAILS (CALL (PLUGINS "/absent.so", &facts), -1, ENOENT);                                     \
      FAILS (CALL (PLUGINS "/one.so/", &facts), -1, ENOTDIR);                                      \
      FAILS (CALL ("/ze-memory/..", &facts), -1, ENOENT);                                          \
      FAILS (CALL ("/ze-memoryx", &facts), -1, ENOENT);                                            \
      CHECK (CALL ("outside", &facts) == 0 && facts.st_size == 7);                                 \
    }                                                                                              \
  while (0)

static void check_facts (void)
{
  CHECK_FACTS (stat, stat);
  CHECK_FACTS (stat64, stat64);
  CHECK_FACTS (lstat, stat);
  CHECK_FACTS (lstat64, stat64);

  CHECK (access (PLUGINS "/one.so", R_OK) == 0);
  CHECK (access (PLUGINS, R_OK | X_OK) == 0);
  FAILS (access (PLUGINS, W_OK), -1, EACCES);
  FAILS (access (PLUGINS "/absent.so", F_OK), -1, ENOENT);
  CHECK (access ("outside", R_OK) == 0);
  CHECK (faccessat (AT_FDCWD, PLUGINS "/one.so", R_OK, 0) == 0);
  CHECK (faccessat (AT_FDCWD, PLUGINS, R_OK, 0) == 0);
  FAILS (faccessat (AT_FDCWD, PLUGINS "/absent.so", R_OK, 0), -1, ENOENT);
  CHECK (faccessat (AT_FDCWD, "outside", R_OK, 0) == 0);

  /* The same file under other spellings of its path. */
  CHECK (access ("//ze-memory//lib/./plugins/../plugins/one.so", R_OK) == 0);
  FAILS (access ("/ze-memory/lib/absent/../top.so", R_OK), -1, ENOENT);
  FAILS (access ("/ze-memory/lib/top.so/../top.so", R_OK), -1, ENOTDIR);
}

#define CHECK_OPEN(CALL, ...)                                                                      \
  do                                                                                               \
    {                                                                                              \
      CHECK (holds (CALL (__VA_ARGS__ PLUGINS "/one.so", O_RDONLY), "one"));                       \
      CHECK (holds (CALL (__VA_ARGS__ PLUGINS "/one.so", O_RDONLY | O_NOFOLLOW), "one"));          \
      FAILS (CALL (__VA_ARGS__ PLUGINS "/absent.so", O_RDONLY), -1, ENOENT);                       \
      FAILS (CALL (__VA_ARGS__ PLUGINS "/new.so", O_CREAT | O_WRONLY, 0600), -1, ENOENT);          \
      FAILS (CALL (__VA_ARGS__ PLUGINS, O_RDONLY | O_DIRECTORY), -1, ENOTSUP);                     \
      CHECK (holds (CALL (__VA_ARGS__ "outside", O_RDONLY), "outside"));                           \
    }                                                                                              \
  while (0)

static void check_open (void)
{
  CHECK_OPEN (open, );
  CHECK_OPEN (open64, );
  CHECK_OPEN (openat, AT_FDCWD, );
  CHECK_OPEN (openat64, AT_FDCWD, );
  CHECK (stream_holds (fopen (PLUGINS "/two.so", "r"), "two"));
  CHECK (stream_holds (fopen64 (PLUGINS "/two.so", "r"), "two"));
  FAILS (fopen (PLUGINS "/absent.so", "r"), NULL, ENOENT);
  FAILS (fopen64 (PLUGINS "/absent.so", "r"), NULL, ENOENT);
  CHECK (stream_holds (fopen ("outside", "r"), "outside"));
  CHECK (stream_holds (fopen64 ("outside", "r"), "outside"));

  /* The program reads its own file by the path it got from its link. */
  char magic[4] = { 0 };
  int number = open (SELF, O_RDONLY);
  CHECK (number >= 0 && read (number, magic, 4) == 4 && !memcmp (magic, "\177ELF", 4));
  close (number);
}

#define CHECK_LINK(CALL, ...)                                                                      \
  do                                                                                               \
    {                                                                                              \
      char to[PATH_MAX];                                                                           \
      memset (to, 'x', sizeof to);                                                                 \
      CHECK (CALL (__VA_ARGS__ "/proc/self/exe", to, sizeof to) == (ssize_t) strlen (SELF)         \
             && !strncmp (to, SELF "x", strlen (SELF) + 1));                                       \
      memset (to, 'x', sizeof to);                                                                 \
      CHECK (CALL (__VA_ARGS__ "/proc/self/exe", to, 5) == 5 && !strncmp (to, "/ze-mx", 6));       \
      FAILS (CALL (__VA_ARGS__ PLUGINS "/one.so", to, sizeof to), -1, EINVAL);                     \
      FAILS (CALL (__VA_ARGS__ PLUGINS "/absent.so", to, sizeof to), -1, ENOENT);                  \
      CHECK (CALL (__VA_ARGS__ "link", to, sizeof to) == 7 && !strncmp (to, "outside", 7));        \
    }                                                                                              \
  while (0)

static void check_links (void)
{
  CHECK_LINK (readlink, );
  CHECK_LINK (readlinkat, AT_FDCWD, );

  char to[PATH_MAX], here[PATH_MAX], want[PATH_MAX + 16];
  CHECK (realpath ("/ze-memory//lib/./plugins/one.so", to) == to
         && !strcmp (to, PLUGINS "/one.so"));
  CHECK (realpath ("/proc/self/exe", to) == to && !strcmp (to, SELF));
  char *own = realpath (PLUGINS, NULL);
  CHECK (own && !strcmp (own, PLUGINS));
  free (own);
  FAILS (realpath (PLUGINS "/absent.so", to), NULL, ENOENT);
  CHECK (getcwd (here, sizeof here) != NULL);
  snprintf (want, sizeof want, "%s/outside", here);
  CHECK (realpath ("link", to) == to && !strcmp (to, want));
  CHECK (__realpath_chk (PLUGINS "/one.so", to, sizeof to) == to
         && !strcmp (to, PLUGINS "/one.so"));
  FAILS (__realpath_chk (PLUGINS "/absent.so", to, sizeof to), NULL, ENOENT);
  CHECK (__realpath_chk ("link", to, sizeof to) == to && !strcmp (to, want));
}

static void check_dlopen (void)
{
  void *plugin = dlopen (PLUGINS "/loadable.so", RTLD_NOW);
  CHECK (plugin != NULL);
  if (plugin)
    {
      int (*answer) (void);
      void *found = dlsym (plugin, "ze_memory_plugin");
      CHECK (found != NULL);
      memcpy (&answer, &found, sizeof found);
      CHECK (found && answer () == 42);
    }
  CHECK (dlopen (PLUGINS "/absent.so", RTLD_NOW) == NULL);
  const char *why = dlerror ();
  CHECK (why && strstr (why, PLUGINS "/absent.so"));
  CHECK (dlopen ("libc.so.6", RTLD_NOW) != NULL);
  CHECK (dlopen (NULL, RTLD_NOW) != NULL);
}

/* No program that this one starts may get a memory file. */
static void check_children (void)
{
  int count = 0;
  for (int number = 3; number <= TABLE_FD; number++)
    {
      int flags = fcntl (number, F_GETFD);
      if (flags < 0)
        continue;
      count++;
      if (!(flags & FD_CLOEXEC))
        fault (__LINE__, "a child program would get memory file %d", number);
    }
  CHECK (count >= 14);
}

/* --- Inside the started program: TestLibraryNamesItsFrames ------------------ */

/* The number, name and inode of one mapping of a memory file. */
struct mapping
{
  char path[PATH_MAX]; /* as /proc/self/maps shows it */
  unsigned long inode;
};

static int same_file (int number, unsigned long inode)
{
  struct stat facts;
  int same = number >= 0 && fstat (number, &facts) == 0 && facts.st_ino == inode;
  if (number >= 0)
    close (number);
  return same;
}

static void check_mapping (const struct mapping *mapping)
{
  char path[PATH_MAX + 64];
  snprintf (path, sizeof path, "/proc/%d/root%s", (int) getpid (), mapping->path);
  if (!same_file (open (path, O_RDONLY), mapping->inode)
      || !same_file (open64 (path, O_RDONLY | O_NOFOLLOW), mapping->inode)
      || !same_file (openat (AT_FDCWD, path, O_RDONLY), mapping->inode)
      || !same_file (openat64 (AT_FDCWD, path, O_RDONLY), mapping->inode))
    fault (__LINE__, "%s does not open the file that is mapped", path);
  snprintf (path, sizeof path, "/proc/self/root%s", mapping->path);
  if (!same_file (open (path, O_RDONLY), mapping->inode))
    fault (__LINE__, "%s does not open the file that is mapped", path);
  FILE *stream = fopen (path, "r");
  if (!stream || !same_file (dup (fileno (stream)), mapping->inode))
    fault (__LINE__, "%s does not open the file that is mapped", path);
  if (stream)
    fclose (stream);
}

static void check_mappings (void)
{
  static const char *const want[] = { "/memfd:bin/check (deleted)", "/memfd:lib/wrapper.so (deleted)",
                                      "/memfd:lib/plugins/loadable.so (deleted)" };
  int met[3] = { 0 };
  char line[PATH_MAX + 256];
  FILE *maps = fopen ("/proc/self/maps", "r");
  CHECK (maps != NULL);
  while (maps && fgets (line, sizeof line, maps))
    {
      struct mapping mapping;
      char *path = strstr (line, "/memfd:");
      if (!path)
        continue;
      line[strcspn (line, "\n")] = 0;
      snprintf (mapping.path, sizeof mapping.path, "%s", path);
      CHECK (sscanf (line, "%*s %*s %*s %*s %lu", &mapping.inode) == 1);
      for (int i = 0; i < 3; i++)
        met[i] += !strcmp (mapping.path, want[i]);
      check_mapping (&mapping);
    }
  if (maps)
    fclose (maps);
  CHECK (met[0] > 0 && met[1] > 0 && met[2] > 0);
}

static void check_root_paths (void)
{
  char path[PATH_MAX];
  CHECK (holds (open ("/proc/self/root/memfd:lib/top.so (deleted)", O_RDONLY), "top"));
  CHECK (holds (open ("/proc/self/root/memfd:" LONGEST " (deleted)", O_RDONLY), "long"));
  CHECK (holds (open ("/ze-memory/" LONGEST, O_RDONLY), "long"));
  FAILS (open ("/proc/self/root/memfd:lib/absent.so (deleted)", O_RDONLY), -1, ENOENT);
  FAILS (open ("/proc/self/root/memfd:lib/top.so", O_RDONLY), -1, ENOENT);
  FAILS (open ("/proc/self/root/memfd:lib/top.so (deleted) ", O_RDONLY), -1, ENOENT);
  FAILS (open ("/proc/self/root/memfd:top.so (deleted)", O_RDONLY), -1, ENOENT);
  FAILS (open ("/proc/self/root/memfd:unnamed (deleted)", O_RDONLY), -1, ENOENT);

  /* The files are those of this process, and of no other one. */
  int parent = getpid ();
  fflush (stdout);
  pid_t child = fork ();
  if (child == 0)
    {
      snprintf (path, sizeof path, "/proc/%d/root/memfd:lib/top.so (deleted)", parent);
      int other = open (path, O_RDONLY);
      snprintf (path, sizeof path, "/proc/%d/root/memfd:lib/top.so (deleted)", (int) getpid ());
      _exit (other < 0 && holds (open (path, O_RDONLY), "top") ? 0 : 1);
    }
  int status = -1;
  waitpid (child, &status, 0);
  if (status)
    fault (__LINE__, "a child opens the wrong files (status %d)", status);
}

static void *in_wrapper, *in_plugin;

/* 0 when a frame of a preloaded and of an opened library each has its name. */
static int frames_are_named (void)
{
  Dl_info frame;
  if (!dladdr (in_wrapper, &frame) || strcmp (frame.dli_fname, WRAPPER))
    return 1;
  if (!frame.dli_sname || strcmp (frame.dli_sname, "rewinddir"))
    return 2;
  if (!dladdr (in_plugin, &frame) || strcmp (frame.dli_fname, PLUGINS "/loadable.so"))
    return 3;
  return 0;
}

static void crashed (int signal_number)
{
  (void) signal_number;
  int number = open ("/proc/self/root/memfd:lib/wrapper.so (deleted)", O_RDONLY);
  _exit (number < 0 ? 4 : frames_are_named ());
}

static void check_frames (void)
{
  void *opened = dlopen (PLUGINS "/loadable.so", RTLD_NOW);
  in_plugin = opened ? dlsym (opened, "ze_memory_plugin") : NULL;
  in_wrapper = dlsym (RTLD_DEFAULT, "rewinddir");
  CHECK (in_plugin && in_wrapper);
  if (!in_plugin || !in_wrapper)
    return;
  CHECK (frames_are_named () == 0);

  Dl_info first, second;
  CHECK (dladdr (in_wrapper, &first) && dladdr (in_wrapper, &second)
         && first.dli_fname == second.dli_fname);
  /* A library of the host keeps its path, and an address of no file stays so. */
  void *in_host = dlsym (RTLD_DEFAULT, "getpid");
  CHECK (in_host && dladdr (in_host, &first) && strstr (first.dli_fname, "/libc.so.6")
         && strncmp (first.dli_fname, "/ze-memory", 10));
  CHECK (dladdr (NULL, &first) == 0);

  check_mappings ();
  check_root_paths ();

  /* The same in a handler, on a small stack of its own, after a real crash. */
  fflush (stdout);
  pid_t child = fork ();
  if (child == 0)
    {
      static char handler_stack[16384];
      stack_t stack = { .ss_sp = handler_stack, .ss_size = sizeof handler_stack };
      struct sigaction action = { .sa_handler = crashed, .sa_flags = SA_ONSTACK };
      if (sigaltstack (&stack, NULL) || sigaction (SIGSEGV, &action, NULL))
        _exit (5);
      volatile int *volatile nowhere = NULL;
      *nowhere = 1;
      _exit (6);
    }
  int status = -1;
  waitpid (child, &status, 0);
  if (status)
    fault (__LINE__, "a crash handler got no names (status %d)", status);
}

/* --- Inside the started program: TestLibraryOpensNeedsWithTheFile ---------- */

static int order_is (const char *want)
{
  const char *order = getenv ("ZE_CHECK_ORDER");
  if (order && !strcmp (order, want))
    return 1;
  printf ("  order is \"%s\", want \"%s\"\n", order ? order : "(none)", want);
  return 0;
}

static void new_order (void) { setenv ("ZE_CHECK_ORDER", "", 1); }

/* What the function called name in an opened file answers, or -1. */
static int answer_of (void *opened, const char *name)
{
  int (*answer) (void);
  void *found = opened ? dlsym (opened, name) : NULL;
  if (!found)
    return -1;
  memcpy (&answer, &found, sizeof found);
  return answer ();
}

static int is_loaded (const char *path)
{
  void *opened = dlopen (path, RTLD_LAZY | RTLD_NOLOAD);
  if (opened)
    dlclose (opened);
  return opened != NULL;
}

static void *open_often (void *path)
{
  long bad = 0;
  for (int round = 0; round < 500; round++)
    {
      void *opened = dlopen (path, round & 1 ? RTLD_NOW : RTLD_LAZY);
      if (!opened)
        {
          bad++;
          continue;
        }
      if (answer_of (opened, "ze_check_outer") != 11)
        bad++;
      if (dlclose (opened))
        bad++;
    }
  return (void *) bad;
}

static void check_needs (void)
{
  /* The starter set the variable, so a constructor before main is seen. */
  CHECK (order_is (""));
  CHECK (!is_loaded (PARTS "/module.so") && !is_loaded (PARTS "/inner.so"));
  CHECK (order_is (""));

  void *first = dlopen (PARTS "/module.so", RTLD_LAZY);
  CHECK (first != NULL);
  CHECK (order_is (" +inner +outer +module"));
  CHECK (answer_of (first, "ze_memory_plugin") == 111);
  CHECK (dlsym (RTLD_DEFAULT, "ze_check_inner") == NULL);

  /* A second open loads nothing, and the last close lets all of it go. */
  void *second = dlopen (PARTS "/module.so", RTLD_NOW);
  CHECK (second == first && order_is (" +inner +outer +module"));
  CHECK (dlclose (second) == 0 && order_is (" +inner +outer +module"));
  CHECK (answer_of (first, "ze_memory_plugin") == 111);
  CHECK (dlclose (first) == 0);
  CHECK (order_is (" +inner +outer +module -module -outer -inner"));
  CHECK (!is_loaded (PARTS "/outer.so") && !is_loaded (PARTS "/inner.so"));

  /* A library that the program opens by its path, beside a file that needs it. */
  new_order ();
  void *outer = dlopen (PARTS "/outer.so", RTLD_NOW);
  CHECK (answer_of (outer, "ze_check_outer") == 11 && order_is (" +inner +outer"));
  first = dlopen (PARTS "/module.so", RTLD_NOW);
  CHECK (first && order_is (" +inner +outer +module"));
  CHECK (dlclose (first) == 0 && answer_of (outer, "ze_check_outer") == 11);
  CHECK (dlclose (outer) == 0 && !is_loaded (PARTS "/inner.so"));

  /* A library that cannot be loaded: the message names it, and nothing stays. */
  new_order ();
  CHECK (dlopen (PARTS "/unlucky.so", RTLD_NOW) == NULL);
  const char *why = dlerror ();
  CHECK (why && strstr (why, PARTS "/broken.so") && strstr (why, "ze_check_absent")
         && !strstr (why, "/proc/self/fd/"));
  CHECK (dlerror () == NULL);
  CHECK (order_is (" +inner -inner") && !is_loaded (PARTS "/inner.so"));
  /* As in the C library, a call that went well takes the message away. */
  CHECK (dlopen (PARTS "/unlucky.so", RTLD_NOW) == NULL);
  CHECK (dlsym (RTLD_DEFAULT, "getpid") != NULL && dlerror () == NULL);
  /* The file itself cannot be loaded, and its library can. */
  CHECK (dlopen (PARTS "/broken.so", RTLD_NOW) == NULL);
  why = dlerror ();
  CHECK (why && strstr (why, PARTS "/broken.so") && !is_loaded (PARTS "/inner.so"));
  CHECK (dlopen (PARTS "/module.so", 0) == NULL && dlerror () != NULL);

  unsetenv ("ZE_CHECK_ORDER"); /* setenv is not safe with threads */
  pthread_t threads[8];
  for (int i = 0; i < 8; i++)
    CHECK (pthread_create (&threads[i], NULL, open_often,
                           (void *) (i & 1 ? PARTS "/module.so" : PARTS "/outer.so")) == 0);
  for (int i = 0; i < 8; i++)
    {
      void *bad = NULL;
      CHECK (pthread_join (threads[i], &bad) == 0);
      if (bad)
        fault (__LINE__, "thread %d met %ld files that did not open", i, (long) bad);
    }
  CHECK (!is_loaded (PARTS "/module.so") && !is_loaded (PARTS "/inner.so"));

  /* RTLD_GLOBAL reaches the libraries of the file. This is the last test, because
     the loader never unloads a library after the program found a symbol in it. */
  CHECK (dlsym (RTLD_DEFAULT, "ze_check_inner") == NULL);
  CHECK (dlopen (PARTS "/module.so", RTLD_NOW | RTLD_GLOBAL) != NULL);
  CHECK (dlsym (RTLD_DEFAULT, "ze_check_inner") != NULL);
}

/* --- Inside the started program: TestLibraryPassesOnUnchanged --------------- */

static void tell (const char *call, long answer)
{
  int error = errno;
  printf ("%s %ld %d\n", call, answer, answer < 0 ? error : 0);
  errno = 0;
}

static void tell_text (const char *call, const char *answer)
{
  int error = errno;
  printf ("%s %s %d\n", call, answer ? answer : "(null)", answer ? 0 : error);
  errno = 0;
}

static const char *hidden (const char *path)
{
  /* The compiler must not see that a path is NULL. */
  const char *volatile at = path;
  return at;
}

static const char *const outside_paths[] = {
  "outside",      "./outside",  "link",           "dangling",       "absent",
  "outside/x",    ".",          "",               "/",              "/ze-memoryx",
  "/ze",          "folder",     "/proc/self/fd",  "ze-memory/lib",  "loop",
  "folder/../ze-memory", "/etc/passwd", "/proc/self/exe/x", "/proc/self/root/etc/passwd",
  "/proc/self/root/memfd:x (deleted)", "/proc/1/root/memfd:x (deleted)", NULL,
};

static void tell_outside (void)
{
  for (int i = 0; i < (int) (sizeof outside_paths / sizeof outside_paths[0]); i++)
    {
      const char *path = hidden (outside_paths[i]);
      char to[PATH_MAX] = { 0 };
      struct stat facts;
      struct stat64 facts64;
      printf ("path %s\n", path ? path : "(null)");
      tell ("access", access (path, R_OK));
      tell ("access mode", access (path, 64));
      tell ("faccessat", faccessat (AT_FDCWD, path, X_OK, 0));
      tell ("faccessat link", faccessat (AT_FDCWD, path, F_OK, AT_SYMLINK_NOFOLLOW));
      tell ("faccessat folder", faccessat (-7, path, F_OK, 0));
      tell ("stat", stat (path, &facts));
      tell ("stat64", stat64 (path, &facts64));
      tell ("lstat", lstat (path, &facts) ? -1 : (long) facts.st_mode);
      tell ("lstat64", lstat64 (path, &facts64) ? -1 : (long) facts64.st_mode);
      int number;
      tell ("open", number = open (path, O_RDONLY));
      close (number);
      tell ("open link", number = open (path, O_RDONLY | O_NOFOLLOW));
      close (number);
      tell ("open64", number = open64 (path, O_RDONLY | O_DIRECTORY));
      close (number);
      /* A new file is made in the work folder alone, and does not outlive its call. */
      int makes = path && path[0] != '/';
      tell ("openat", number = openat (AT_FDCWD, path, makes ? O_CREAT | O_EXCL | O_RDWR : O_RDWR,
                                       0640));
      close (number);
      if (makes && number >= 0)
        unlink (path);
      tell ("openat64", number = openat64 (-7, path, O_RDONLY));
      close (number);
      memset (to, 0, sizeof to);
      tell ("readlink", readlink (path, to, 4));
      printf ("%s\n", to);
      memset (to, 0, sizeof to);
      tell ("readlinkat", readlinkat (AT_FDCWD, path, to, sizeof to));
      printf ("%s\n", to);
      tell ("readlink size", readlink (path, to, 0));
      if (path && !strncmp (path, "/proc", 5))
        continue; /* its real path holds the number of the process */
      tell_text ("realpath", realpath (path, to));
      char *own = realpath (path, NULL);
      tell_text ("realpath NULL", own);
      free (own);
      tell_text ("__realpath_chk", __realpath_chk (path, to, sizeof to));
      if (!path)
        continue; /* the C library reads the name of a folder or stream itself */
      FILE *stream = fopen (path, "r");
      tell ("fopen", stream ? 0 : -1);
      if (stream)
        fclose (stream);
      stream = fopen64 (path, "bad mode");
      tell ("fopen64", stream ? 0 : -1);
      if (stream)
        fclose (stream);
      DIR *folder = opendir (path);
      tell ("opendir", folder ? 0 : -1);
      if (folder)
        {
          tell ("dirfd", dirfd (folder) >= 0);
          closedir (folder);
        }
      void *loaded = dlopen (path, RTLD_NOW);
      tell_text ("dlopen", loaded ? "loaded" : dlerror ());
    }

  /* The mode of a new file reaches the kernel. */
  struct stat facts;
  umask (0);
  int made = open ("made", O_CREAT | O_WRONLY, 0651);
  tell ("fstat", fstat (made, &facts) ? -1 : (long) facts.st_mode);
  close (made);
  unlink ("made");
  made = open (".", O_TMPFILE | O_WRONLY, 0615);
  tell ("fstat O_TMPFILE", made < 0 || fstat (made, &facts) ? -1 : (long) facts.st_mode);
  close (made);

  /* The C library ends a program whose buffer is too small. */
  fflush (stdout);
  pid_t child = fork ();
  if (child == 0)
    {
      static char small[16];
      close (2);
      __realpath_chk ("outside", small, sizeof small);
      _exit (0);
    }
  int status = 0;
  waitpid (child, &status, 0);
  printf ("__realpath_chk small %d\n", status);
}

/* --- Inside the started program: TestLibraryFoldersInThreads ---------------- */

static void *list_often (void *unused)
{
  (void) unused;
  long bad = 0;
  for (int round = 0; round < 20000; round++)
    {
      int met[3] = { 0 };
      DIR *folder = opendir (PLUGINS);
      if (!folder)
        {
          bad++;
          continue;
        }
      if (entries (folder, round & 1, plugins, met) != 3 || met[0] != 1 || met[1] != 1
          || met[2] != 1)
        bad++;
      if (closedir (folder))
        bad++;
    }
  return (void *) bad;
}

static void check_threads (void)
{
  pthread_t threads[16];
  for (int i = 0; i < 16; i++)
    CHECK (pthread_create (&threads[i], NULL, list_often, NULL) == 0);
  for (int i = 0; i < 16; i++)
    {
      void *bad = NULL;
      CHECK (pthread_join (threads[i], &bad) == 0);
      if (bad)
        fault (__LINE__, "thread %d met %ld bad listings", i, (long) bad);
    }

  DIR *open_folders[16];
  for (int i = 0; i < 16; i++)
    {
      open_folders[i] = opendir (PLUGINS);
      CHECK (open_folders[i] != NULL);
    }
  FAILS (opendir (PLUGINS), NULL, EMFILE);
  CHECK (closedir (open_folders[7]) == 0);
  open_folders[7] = opendir (PLUGINS);
  CHECK (open_folders[7] != NULL);
  DIR *outside = opendir (".");
  CHECK (outside != NULL);
  if (outside)
    closedir (outside);
  for (int i = 0; i < 16; i++)
    CHECK (open_folders[i] && closedir (open_folders[i]) == 0);
}

/* --- Starting the program from memory ---------------------------------------- */

static _Noreturn void give_up (const char *what)
{
  printf ("check: %s: %s\n", what, strerror (errno));
  fflush (stdout);
  _exit (3);
}

static int memory_file (const char *name, const void *bytes, size_t size, int seals)
{
  int number = memfd_create (name, MFD_ALLOW_SEALING | MFD_EXEC);
  if (number < 0)
    give_up ("memfd_create");
  for (size_t done = 0; done < size;)
    {
      ssize_t more = write (number, (const char *) bytes + done, size - done);
      if (more <= 0)
        give_up ("write a memory file");
      done += (size_t) more;
    }
  if (lseek (number, 0, SEEK_SET) || (seals && fcntl (number, F_ADD_SEALS, seals)))
    give_up ("seal a memory file");
  return number;
}

static const char *self, *library, *parts;

static int copy_of (const char *name, const char *path);

static int part (const char *name, const char *file)
{
  char path[PATH_MAX];
  snprintf (path, sizeof path, "%s/%s", parts, file);
  return copy_of (name, path);
}

static int copy_of (const char *name, const char *path)
{
  struct stat facts;
  int from = open (path, O_RDONLY | O_CLOEXEC);
  if (from < 0 || fstat (from, &facts))
    give_up (path);
  void *bytes = mmap (NULL, (size_t) facts.st_size, PROT_READ, MAP_PRIVATE, from, 0);
  if (bytes == MAP_FAILED)
    give_up (path);
  int number = memory_file (name, bytes, (size_t) facts.st_size, SEALS);
  munmap (bytes, (size_t) facts.st_size);
  close (from);
  return number;
}

/* What stands at number 1000 in one start. */
struct table
{
  const char *what;  /* names the case in a failure */
  const char *why;   /* what the refusal has to say */
  const char *text;  /* NULL for the right table; %1$d to %3$d are open numbers */
  int seals;
  int cut; /* bytes to leave out at the end of the right table */
  int absent;
};

/* Becomes this program in memory, doing what mode says. It does not return. */
static _Noreturn void become (const char *mode, const struct table *with)
{
  int program = copy_of ("bin/check", self);
  char program_path[32], library_path[32], text[4096];
  snprintf (program_path, sizeof program_path, "/proc/self/fd/%d", program);
  if (!with)
    {
      execl (LOADER, LOADER, "--argv0", "check", program_path, mode, (char *) NULL);
      give_up (LOADER);
    }
  int wrapper = copy_of ("lib/wrapper.so", library);
  snprintf (library_path, sizeof library_path, "/proc/self/fd/%d", wrapper);
  int one = memory_file ("lib/plugins/one.so", "one", 3, SEALS);
  int two = memory_file ("lib/plugins/two.so", "two", 3, SEALS);
  int top = memory_file ("lib/top.so", "top", 3, SEALS);
  int longest = memory_file (LONGEST, "long", 4, SEALS);
  int unnamed = memory_file ("unnamed", "unnamed", 7, SEALS);
  int loadable = part ("lib/plugins/loadable.so", "plugin.so");
  int inner = part ("parts/inner.so", "inner.so"), outer = part ("parts/outer.so", "outer.so");
  int module = part ("parts/module.so", "module.so");
  int broken = part ("parts/broken.so", "broken.so");
  int unlucky = part ("parts/unlucky.so", "unlucky.so");
  if (with->text)
    snprintf (text, sizeof text, with->text, program, one, two);
  else
    snprintf (text, sizeof text,
              "ze-memory-table 2 13\n" SELF "\n%d " SELF "\n%d " PLUGINS "/one.so\n%d " PLUGINS
              "/two.so\n%d /ze-memory/lib/top.so\n%d " PLUGINS "/loadable.so\n%d " WRAPPER
              "\n%d /ze-memory/" LONGEST "\n%d\n"
              "%d %d %d " PARTS "/module.so\n%d %d " PARTS "/outer.so\n%d " PARTS "/inner.so\n"
              "%d %d " PARTS "/broken.so\n%d %d %d " PARTS "/unlucky.so\n",
              program, one, two, top, loadable, wrapper, longest, unnamed, module, inner, outer,
              outer, inner, inner, broken, inner, unlucky, inner, broken);
  int table = memory_file ("table", text, strlen (text) - (size_t) with->cut, with->seals);
  if (!with->absent && dup2 (table, TABLE_FD) != TABLE_FD)
    give_up ("put the table at its number");
  close (table);
  execl (LOADER, LOADER, "--argv0", "check", "--preload", library_path, program_path, mode,
         (char *) NULL);
  give_up (LOADER);
}

/* Runs one start to its end, and answers its status and what it wrote. */
static int run (const char *mode, const struct table *with, char *output, size_t output_size)
{
  int ends[2];
  fflush (stdout);
  if (pipe2 (ends, O_CLOEXEC))
    give_up ("pipe2");
  pid_t child = fork ();
  if (child < 0)
    give_up ("fork");
  if (child == 0)
    {
      dup2 (ends[1], 1);
      dup2 (ends[1], 2);
      become (mode, with);
    }
  close (ends[1]);
  size_t size = 0;
  for (;;)
    {
      ssize_t more = read (ends[0], output + size, output_size - 1 - size);
      if (more <= 0)
        break;
      size += (size_t) more;
    }
  output[size] = 0;
  close (ends[0]);
  int status = 0;
  waitpid (child, &status, 0);
  return status;
}

static const struct table right = { "the right table", NULL, NULL, SEALS, 0, 0 };

static int report (const char *test, int failed, const char *output)
{
  printf ("%s %s\n", failed ? "FAIL" : "ok", test);
  if (failed)
    printf ("%s", output);
  return failed;
}

static int run_inside (const char *test, const char *mode)
{
  static char output[1 << 16];
  int status = run (mode, &right, output, sizeof output);
  return report (test, status != 0 || !strstr (output, "main ran\n"), output);
}

static int run_unchanged (void)
{
  static char with[1 << 18], without[1 << 18], detail[2048];
  int status = run ("outside", &right, with, sizeof with);
  int bare = run ("outside", NULL, without, sizeof without);
  int failed = status || bare || !strstr (with, "__realpath_chk small") || strcmp (with, without);
  size_t at = 0, line = 0;
  while (with[at] && with[at] == without[at])
    if (with[at++] == '\n')
      line = at;
  snprintf (detail, sizeof detail,
            "  status %d with the library, %d without\n  with:    %.200s\n  without: %.200s\n",
            status, bare, with + line, without + line);
  return report ("TestLibraryPassesOnUnchanged", failed, detail);
}

#define HEAD "ze-memory-table 2 1\n" SELF "\n"

static int run_refusals (void)
{
  static const struct table wrong[] = {
    { "no table", "is missing",
      NULL, SEALS, 0, 1 },
    { "a table that is not sealed", "is not sealed",
      NULL, 0, 0, 0 },
    { "a table that can still be written", "is not sealed",
      NULL, SEALS & ~F_SEAL_WRITE, 0, 0 },
    { "a table cut inside a line", "is cut",
      NULL, SEALS, 1, 0 },
    { "an empty table", "is cut",
      "", SEALS, 0, 0 },
    { "a table cut at the end of a line", "is cut",
      "ze-memory-table 2 2\n" SELF "\n%1$d " SELF "\n", SEALS, 0, 0 },
    { "an older version", "another format",
      "ze-memory-table 1 1\n" SELF "\n%1$d " SELF "\n", SEALS, 0, 0 },
    { "a foreign format", "another format",
      "another-table 2 1\n" SELF "\n%1$d " SELF "\n", SEALS, 0, 0 },
    { "more files than promised", "more memory files than its first line says",
      HEAD "%1$d " SELF "\n%2$d\n", SEALS, 0, 0 },
    { "too many files", "too many memory files",
      "ze-memory-table 2 1001\n" SELF "\n%1$d " SELF "\n", SEALS, 0, 0 },
    { "a program that has no file", "lacks the program itself",
      HEAD "%1$d /ze-memory/bin/other\n", SEALS, 0, 0 },
    { "a name outside", "outside /ze-memory",
      HEAD "%1$d /lib/check\n", SEALS, 0, 0 },
    { "a name with a parent folder", "leads to a parent folder",
      HEAD "%1$d /ze-memory/bin/../check\n", SEALS, 0, 0 },
    { "a name with an empty part", "an empty part",
      HEAD "%1$d /ze-memory/bin//check\n", SEALS, 0, 0 },
    { "a name that ends in a slash", "an empty part",
      HEAD "%1$d /ze-memory/bin/\n", SEALS, 0, 0 },
    { "a name that no memory file can have", "longer than Linux lets",
      HEAD "%1$d /ze-memory/" TOO_LONG "\n", SEALS, 0, 0 },
    { "a need that is not in the list", "one that is not in the list",
      "ze-memory-table 2 1\n" SELF "\n%1$d 900 " SELF "\n", SEALS, 0, 0 },
    { "a need of itself", "needs itself",
      "ze-memory-table 2 1\n" SELF "\n%1$d %1$d " SELF "\n", SEALS, 0, 0 },
    { "needs without a name", "has no name",
      "ze-memory-table 2 2\n" SELF "\n%1$d " SELF "\n%2$d %1$d\n", SEALS, 0, 0 },
    { "a need that is no number", "has no number", HEAD "%1$d x " SELF "\n", SEALS, 0, 0 },
    { "too many needs", "needs too many libraries",
      "ze-memory-table 2 2\n" SELF "\n%1$d" N65 " " SELF "\n%2$d\n", SEALS, 0, 0 },
    { "a name twice", "a name twice",
      "ze-memory-table 2 2\n" SELF "\n%1$d " SELF "\n%2$d " SELF "\n", SEALS, 0, 0 },
    { "a number twice", "a number twice",
      "ze-memory-table 2 2\n" SELF "\n%1$d " SELF "\n%1$d\n", SEALS, 0, 0 },
    { "a number that is not open", "is not open",
      "ze-memory-table 2 2\n" SELF "\n%1$d " SELF "\n900\n", SEALS, 0, 0 },
    { "standard output as a memory file", "no memory file can have",
      "ze-memory-table 2 2\n" SELF "\n%1$d " SELF "\n1\n", SEALS, 0, 0 },
    { "a line without a number", "has no number",
      HEAD SELF "\n", SEALS, 0, 0 },
    { "a number with a letter", "is malformed",
      HEAD "%1$dx " SELF "\n", SEALS, 0, 0 },
    { "a number that is too long", "is too long",
      HEAD "4294967303 " SELF "\n", SEALS, 0, 0 },
  };
  static char output[1 << 16], detail[1 << 16];
  size_t used = 0;
  int failed = 0;
  detail[0] = 0;
  for (size_t i = 0; i < sizeof wrong / sizeof wrong[0]; i++)
    {
      int status = run ("answers", &wrong[i], output, sizeof output);
      int refused = WIFEXITED (status) && WEXITSTATUS (status) == 127
                    && !strncmp (output, "error: this program cannot start from memory: ", 46)
                    && strstr (output, wrong[i].why) && strstr (output, "\nfix: ") && !strstr (output, "main ran");
      if (refused || used > sizeof detail / 2)
        continue;
      failed = 1;
      used += (size_t) snprintf (detail + used, sizeof detail - used,
                                 "  %s: status %d, output: %.300s\n", wrong[i].what, status, output);
    }
  return report ("TestLibraryRefusesMissingTable", failed, detail);
}

static void prepare (const char *folder)
{
  if (chdir (folder))
    give_up (folder);
  int number = open ("outside", O_CREAT | O_EXCL | O_WRONLY, 0644);
  if (number < 0 || write (number, "outside", 7) != 7 || close (number))
    give_up ("write a file outside the memory");
  if (symlink ("outside", "link") || symlink ("dangling-target", "dangling")
      || symlink ("loop", "loop") || mkdir ("folder", 0755))
    give_up ("prepare the work folder");
}

int main (int argc, char **argv)
{
  if (argc == 2)
    {
      if (!strcmp (argv[1], "outside"))
        {
          tell_outside ();
          return 0;
        }
      printf ("main ran\n");
      CHECK (!strcmp (argv[0], "check"));
      if (!strcmp (argv[1], "answers"))
        {
          check_children ();
          check_folders ();
          check_facts ();
          check_open ();
          check_links ();
          check_dlopen ();
        }
      if (!strcmp (argv[1], "needs"))
        check_needs ();
      if (!strcmp (argv[1], "frames"))
        check_frames ();
      if (!strcmp (argv[1], "threads"))
        check_threads ();
      return faults ? 1 : 0;
    }
  if (argc != 4)
    {
      printf ("usage: check <memlib.so> <folder of the shared libraries> <empty work folder>\n");
      return 2;
    }
  self = realpath (argv[0], NULL);
  library = realpath (argv[1], NULL);
  parts = realpath (argv[2], NULL);
  if (!self || !library || !parts)
    give_up ("find the program and the libraries");
  prepare (argv[3]);

  int failed = 0;
  failed += run_inside ("TestLibraryAnswersEachCall", "answers");
  failed += run_unchanged ();
  failed += run_inside ("TestLibraryFoldersInThreads", "threads");
  failed += run_inside ("TestLibraryNamesItsFrames", "frames");
  setenv ("ZE_CHECK_ORDER", "", 1);
  failed += run_inside ("TestLibraryOpensNeedsWithTheFile", "needs");
  unsetenv ("ZE_CHECK_ORDER");
  failed += run_refusals ();
  return failed ? 1 : 0;
}

#endif
