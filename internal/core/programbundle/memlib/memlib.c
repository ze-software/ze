//go:build ignore

/*
 * The constraint above keeps this file out of the Go package beside it: Ze
 * builds with CGO_ENABLED=0, and Go refuses a package holding a C file it would
 * have to compile. zig cc reads the line as a comment.
 * `./le build memory-library update` compiles this file.
 *
 * What it is: a library that is loaded before a program which Ze starts from
 * memory. The files of such a program are sealed memory files, which have a
 * number and no name. This library gives them names under /ze-memory: it answers
 * the program's calls about those names, and passes every other call on. It
 * works for any program that makes its file calls through the C library.
 *
 * The table. Before Ze becomes the program, it puts one more sealed memory file
 * at number 1000, with its file offset at 0:
 *
 *     ze-memory-table 2 5
 *     /ze-memory/bin/example
 *     27 /ze-memory/bin/example
 *     30 32 31 /ze-memory/lib/plugins/one.so
 *     31 32 /ze-memory/lib/example.so
 *     32 /ze-memory/lib/inner.so
 *     28
 *
 * Line 1 is the name of the format, its version and the number of memory files.
 * Line 2 is the program's own path, which has to be one of the names. Each other
 * line is the number of a memory file and its name, or the number alone for a
 * file that needs none, such as the loader. The count is what shows a table that
 * was cut at the end of a line.
 *
 * Between the two stand the numbers of the libraries that the file needs and that
 * are not loaded with the program, each one after those it needs itself. Above,
 * the plugin needs example.so, which needs inner.so. The loader cannot find them,
 * because they have no name in a folder, so dlopen opens them before the plugin.
 * They must not be loaded with the program: their constructors would then run
 * before the program's own.
 *
 * Ze creates each named memory file under the part of its name below /ze-memory,
 * so the kernel shows the third file above as /memfd:lib/example.so (deleted).
 * That is how a crash report names the files the program ran from: dladdr answers
 * the name of the table, and a path that a program made from /proc/<pid>/maps
 * opens the file (mapped_file).
 *
 * With no table, or with one that breaks a rule, the library says why on
 * standard error and ends the process. Ze alone loads it, so that is a defect in
 * Ze, and the program must not run with half of its files.
 *
 * Safety with threads. The table is read once, before the program's main, and is
 * never written again. The 16 places for open folders are taken and given back
 * with atomic operations. As in the C library, one open folder belongs to one
 * thread at a time. The library allocates no memory of its own.
 *
 * Safety in a signal handler. A program that crashed calls dladdr and open from
 * its handler. Neither answer allocates, takes a lock or sets anything up: the
 * comment at ready says why.
 *
 * What it may import from the C library is a closed list, which
 * TestLibraryImportsOnlyListedSymbols holds. That is why this file writes a few
 * loops that a C library function would replace.
 */

#define _GNU_SOURCE
#include <dirent.h>
#include <dlfcn.h>
#include <errno.h>
#include <fcntl.h>
#include <limits.h>
#include <pthread.h>
#include <stdarg.h>
#include <stddef.h>
#include <stdio.h>
#include <string.h>
#include <sys/stat.h>
#include <unistd.h>

#define ANSWERS __attribute__ ((visibility ("default")))

#define ROOT "/ze-memory"
#define ROOT_SIZE (sizeof ROOT - 1)
#define OWN_LINK "/proc/self/exe"
#define TABLE_FD 1000
#define FORMAT "ze-memory-table 2 "
#define SEALS (F_SEAL_SEAL | F_SEAL_SHRINK | F_SEAL_GROW | F_SEAL_WRITE)

#define FILES_MAX 1000
#define TABLE_SIZE_MAX (256 * 1024)
#define NAME_SIZE_MAX 512
#define MEMFD_NAME_MAX 249 /* what memfd_create accepts, without the final zero */
#define LINK_SIZE_MAX 24
#define FOLDERS_MAX 16
#define NEEDS_MAX 64 /* libraries that one file needs */
#define ALL_NEEDS_MAX (16 * 1024)
#define MESSAGE_SIZE 1024

/* One memory file. A file without a name is one that nothing asks for. */
struct file
{
  const char *name;
  int number;
  int needs_first, needs_count; /* its part of needs */
  char link[LINK_SIZE_MAX]; /* /proc/self/fd/<number> */
};

/* One open folder of the table. */
struct folder
{
  int taken;
  int next; /* the entry of files that readdir looks at next */
  char name[NAME_SIZE_MAX];
  struct dirent entry;
};

static struct file files[FILES_MAX];
static int file_count;
static int needs[ALL_NEEDS_MAX]; /* numbers of memory files */
static int needs_count;
static const struct file *own;
static struct folder folders[FOLDERS_MAX];
static char table[TABLE_SIZE_MAX + 1];

/* The functions of the C library that the answers go on to. */
static struct
{
  DIR *(*opendir) (const char *);
  struct dirent *(*readdir) (DIR *);
  struct dirent64 *(*readdir64) (DIR *);
  void (*rewinddir) (DIR *);
  int (*closedir) (DIR *);
  int (*dirfd) (DIR *);
  int (*stat) (const char *, struct stat *);
  int (*stat64) (const char *, struct stat64 *);
  int (*lstat) (const char *, struct stat *);
  int (*lstat64) (const char *, struct stat64 *);
  int (*access) (const char *, int);
  int (*faccessat) (int, const char *, int, int);
  int (*open) (const char *, int, ...);
  int (*open64) (const char *, int, ...);
  int (*openat) (int, const char *, int, ...);
  int (*openat64) (int, const char *, int, ...);
  FILE *(*fopen) (const char *, const char *);
  FILE *(*fopen64) (const char *, const char *);
  ssize_t (*readlink) (const char *, char *, size_t);
  ssize_t (*readlinkat) (int, const char *, char *, size_t);
  char *(*realpath) (const char *, char *);
  char *(*realpath_chk) (const char *, char *, size_t);
  void *(*dlopen) (const char *, int);
  int (*dlclose) (void *);
  char *(*dlerror) (void);
  int (*dladdr) (const void *, Dl_info *);
  pid_t (*getpid) (void);
  void *(*malloc) (size_t);
} next;

/* --- The table ------------------------------------------------------------ */

static void say (const char *text)
{
  size_t left = strlen (text);
  while (left > 0)
    {
      ssize_t done = write (2, text, left);
      if (done < 0 && errno == EINTR)
        continue;
      if (done <= 0)
        return;
      text += done;
      left -= (size_t) done;
    }
}

static _Noreturn void refuse (const char *why)
{
  say ("error: this program cannot start from memory: ");
  say (why);
  say ("\nZe prepares the list of its memory files before it starts a program. "
       "This list is a defect in Ze, and no setting corrects it\n"
       "fix: Contact your Ze maintainer for a corrected build.\n");
  _exit (127);
}

static void find (void *to, const char *name)
{
  void *found = dlsym (RTLD_NEXT, name);
  if (!found)
    refuse ("the C library lacks a function that Ze has to answer for");
  memcpy (to, &found, sizeof found);
}

/* Reads a decimal number that ends at stop, and answers what follows it. */
static const char *read_number (const char *at, char stop, char other, int *value)
{
  int total = 0;
  const char *start = at;
  while (*at >= '0' && *at <= '9')
    {
      if (at - start == 6)
        refuse ("a number in the list of memory files is too long");
      total = total * 10 + (*at - '0');
      at++;
    }
  if (at == start)
    refuse ("a line of the list of memory files has no number");
  if (*start == '0')
    refuse ("a number in the list of memory files starts with 0");
  if (*at != stop && *at != other)
    refuse ("a line of the list of memory files is malformed");
  *value = total;
  return at;
}

static void write_link (struct file *file)
{
  static const char prefix[] = "/proc/self/fd/";
  char digits[8];
  size_t size = sizeof prefix - 1, count = 0;
  memcpy (file->link, prefix, size);
  for (int left = file->number; left > 0; left /= 10)
    digits[count++] = (char) ('0' + left % 10);
  while (count > 0)
    file->link[size++] = digits[--count];
  file->link[size] = 0;
}

/* Refuses a name that a path of the program could not reach as it is written. */
static void check_name (const char *name)
{
  if (strncmp (name, ROOT "/", ROOT_SIZE + 1))
    refuse ("a name in the list of memory files is outside /ze-memory");
  if (strlen (name + ROOT_SIZE + 1) > MEMFD_NAME_MAX)
    refuse ("a name in the list of memory files is longer than Linux lets a memory file have");
  for (const char *part = name + ROOT_SIZE; *part;)
    {
      const char *start = ++part;
      while (*part && *part != '/')
        part++;
      size_t size = (size_t) (part - start);
      if (size == 0)
        refuse ("a name in the list of memory files has an empty part");
      if (size > NAME_MAX)
        refuse ("a part of a name in the list of memory files is too long");
      if (size == 1 && start[0] == '.')
        refuse ("a name in the list of memory files has a part that is a dot");
      if (size == 2 && start[0] == '.' && start[1] == '.')
        refuse ("a name in the list of memory files leads to a parent folder");
    }
}

static const struct file *file_named (const char *name)
{
  for (int i = 0; i < file_count; i++)
    if (files[i].name && !strcmp (files[i].name, name))
      return &files[i];
  return NULL;
}

static size_t read_table (void)
{
  int seals = fcntl (TABLE_FD, F_GET_SEALS);
  if (seals < 0)
    refuse ("the list of its memory files is missing");
  if ((seals & SEALS) != SEALS)
    refuse ("the list of its memory files is not sealed");
  size_t size = 0;
  for (;;)
    {
      if (size == sizeof table)
        refuse ("the list of its memory files is too long");
      ssize_t done = read (TABLE_FD, table + size, sizeof table - size);
      if (done < 0 && errno == EINTR)
        continue;
      if (done < 0)
        refuse ("the list of its memory files cannot be read");
      if (done == 0)
        return size;
      size += (size_t) done;
    }
}

/* Ends the line that starts at line, and answers the start of the next one. */
static char *end_line (char *line, const char *end)
{
  while (line < end && *line != '\n')
    if (!*line++)
      refuse ("the list of its memory files holds a zero byte");
  if (line == end)
    refuse ("the list of its memory files is cut");
  *line = 0;
  return line + 1;
}

static const struct file *file_numbered (int number)
{
  for (int i = 0; i < file_count; i++)
    if (files[i].number == number)
      return &files[i];
  return NULL;
}

/* Reads the numbers between a file's own number and its name. */
static const char *read_needs (const char *at, struct file *file)
{
  file->needs_first = needs_count;
  while (*at == ' ' && at[1] != '/')
    {
      if (file->needs_count == NEEDS_MAX || needs_count == ALL_NEEDS_MAX)
        refuse ("a memory file of the list needs too many libraries");
      at = read_number (at + 1, 0, ' ', &needs[needs_count]);
      needs_count++;
      file->needs_count++;
    }
  if (file->needs_count > 0 && !*at)
    refuse ("a memory file of the list needs libraries and has no name");
  return at;
}

/* A library may stand below the file that needs it, so this runs at the end. */
static void check_needs (void)
{
  for (int i = 0; i < file_count; i++)
    for (int j = 0; j < files[i].needs_count; j++)
      {
        int number = needs[files[i].needs_first + j];
        if (number == files[i].number)
          refuse ("a memory file of the list needs itself");
        if (!file_numbered (number))
          refuse ("a memory file of the list needs one that is not in the list");
      }
}

static void add_file (const char *line)
{
  struct file *file = &files[file_count];
  const char *after = read_number (line, 0, ' ', &file->number);
  if (file->number <= 2 || file->number >= TABLE_FD)
    refuse ("the list of memory files holds a number that no memory file can have");
  if (file_numbered (file->number))
    refuse ("the list of memory files holds a number twice");
  after = read_needs (after, file);
  if (*after)
    {
      check_name (after + 1);
      if (file_named (after + 1))
        refuse ("the list of memory files holds a name twice");
      file->name = after + 1;
    }
  if (fcntl (file->number, F_SETFD, FD_CLOEXEC) < 0)
    refuse ("a memory file of the list is not open");
  write_link (file);
  file_count++;
}

static void load (void)
{
  int before = errno;
  size_t size = read_table ();
  const char *end = table + size;
  char *line = table, *rest = end_line (line, end);
  int promised;

  if (strncmp (line, FORMAT, sizeof FORMAT - 1))
    refuse ("the list of its memory files has another format than this library reads");
  read_number (line + sizeof FORMAT - 1, 0, 0, &promised);
  if (promised > FILES_MAX)
    refuse ("the list names too many memory files");

  const char *own_name = rest;
  rest = end_line (rest, end);
  while (rest < end)
    {
      line = rest;
      rest = end_line (line, end);
      if (file_count == promised)
        refuse ("the list holds more memory files than its first line says");
      add_file (line);
    }
  if (file_count < promised)
    refuse ("the list of its memory files is cut");
  check_needs ();
  own = file_named (own_name);
  if (!own)
    refuse ("the list of its memory files lacks the program itself");
  if (fcntl (TABLE_FD, F_SETFD, FD_CLOEXEC) < 0)
    refuse ("the list of its memory files cannot be kept from other programs");

  find (&next.opendir, "opendir");
  find (&next.readdir, "readdir");
  find (&next.readdir64, "readdir64");
  find (&next.rewinddir, "rewinddir");
  find (&next.closedir, "closedir");
  find (&next.dirfd, "dirfd");
  find (&next.stat, "stat");
  find (&next.stat64, "stat64");
  find (&next.lstat, "lstat");
  find (&next.lstat64, "lstat64");
  find (&next.access, "access");
  find (&next.faccessat, "faccessat");
  find (&next.open, "open");
  find (&next.open64, "open64");
  find (&next.openat, "openat");
  find (&next.openat64, "openat64");
  find (&next.fopen, "fopen");
  find (&next.fopen64, "fopen64");
  find (&next.readlink, "readlink");
  find (&next.readlinkat, "readlinkat");
  find (&next.realpath, "realpath");
  find (&next.realpath_chk, "__realpath_chk");
  find (&next.dlopen, "dlopen");
  find (&next.dlclose, "dlclose");
  find (&next.dlerror, "dlerror");
  find (&next.dladdr, "dladdr");
  find (&next.getpid, "getpid");
  /* The caller of realpath frees the answer, so it has to come from the malloc
     that the program itself uses, which need not be the C library's. */
  void *found = dlsym (RTLD_DEFAULT, "malloc");
  if (!found)
    refuse ("the program has no malloc");
  memcpy (&next.malloc, &found, sizeof found);
  errno = before;
}

/*
 * Another library may call an answer before the constructor below ran, so each
 * answer asks here. A signal handler may ask too. The constructor runs before the
 * program's main, and so before the program can install a handler, and from then
 * on pthread_once reads one word and returns: no lock, no wait and no setup.
 */
static void ready (void)
{
  static pthread_once_t once = PTHREAD_ONCE_INIT;
  pthread_once (&once, load);
}

__attribute__ ((constructor)) static void start (void)
{
  ready ();
}

/* --- What a path names ----------------------------------------------------- */

enum kind
{
  OUTSIDE, /* not ours: the call goes on unchanged */
  MISSING, /* under /ze-memory, and in no line of the table */
  FILE_OF_TABLE,
  FOLDER_OF_TABLE,
};

struct place
{
  enum kind kind;
  int error;               /* why a MISSING path is missing */
  const struct file *file; /* set for FILE_OF_TABLE */
};

static int is_folder (const char *name, size_t size)
{
  for (int i = 0; i < file_count; i++)
    if (files[i].name && !strncmp (files[i].name, name, size) && files[i].name[size] == '/')
      return 1;
  return 0;
}

/*
 * Says what path names, and writes its plain form to name: without doubled
 * slashes, dots and a slash at the end. Like the kernel it refuses a step into
 * or out of something that is not a folder.
 */
static struct place look_up (const char *path, char name[NAME_SIZE_MAX])
{
  struct place outside = { OUTSIDE, 0, NULL };
  struct place missing = { MISSING, ENOENT, NULL };

  ready ();
  if (!path)
    return outside;
  if (!strcmp (path, OWN_LINK))
    {
      memcpy (name, own->name, strlen (own->name) + 1);
      return (struct place) { FILE_OF_TABLE, 0, own };
    }
  while (path[0] == '/' && path[1] == '/')
    path++;
  if (strncmp (path, ROOT, ROOT_SIZE))
    return outside;
  if (path[ROOT_SIZE] && path[ROOT_SIZE] != '/')
    return outside;

  size_t size = ROOT_SIZE;
  memcpy (name, ROOT, ROOT_SIZE);
  path += ROOT_SIZE;
  while (*path)
    {
      /* A slash follows what name holds, so that has to be a folder. */
      name[size] = 0;
      if (!is_folder (name, size))
        {
          if (file_named (name))
            missing.error = ENOTDIR;
          return missing;
        }
      while (*path == '/')
        path++;
      const char *part = path;
      while (*path && *path != '/')
        path++;
      size_t part_size = (size_t) (path - part);
      if (part_size == 0)
        break;
      if (part_size == 1 && part[0] == '.')
        continue;
      if (part_size == 2 && part[0] == '.' && part[1] == '.')
        {
          /* Nothing outside /ze-memory is reached through it. */
          if (size == ROOT_SIZE)
            return missing;
          while (name[size - 1] != '/')
            size--;
          size--;
          continue;
        }
      if (part_size > NAME_MAX || size + 1 + part_size >= NAME_SIZE_MAX)
        {
          missing.error = ENAMETOOLONG;
          return missing;
        }
      name[size] = '/';
      memcpy (name + size + 1, part, part_size);
      size += 1 + part_size;
    }
  name[size] = 0;

  const struct file *file = file_named (name);
  if (file)
    return (struct place) { FILE_OF_TABLE, 0, file };
  if (is_folder (name, size))
    return (struct place) { FOLDER_OF_TABLE, 0, NULL };
  return missing;
}

static int fail (int error)
{
  errno = error;
  return -1;
}

/* --- Folders --------------------------------------------------------------- */

/* Answers the open folder of the table that dir is, or NULL for another one. */
static struct folder *ours (const DIR *dir)
{
  const char *at = (const char *) dir, *first = (const char *) folders;
  if (at < first || at >= first + sizeof folders)
    return NULL;
  return (struct folder *) dir;
}

ANSWERS DIR *opendir (const char *path)
{
  char name[NAME_SIZE_MAX];
  struct place place = look_up (path, name);
  switch (place.kind)
    {
    case OUTSIDE:
      return next.opendir (path);
    case MISSING:
      errno = place.error;
      return NULL;
    case FILE_OF_TABLE:
      errno = ENOTDIR;
      return NULL;
    case FOLDER_OF_TABLE:
      break;
    }
  for (int i = 0; i < FOLDERS_MAX; i++)
    {
      int expected = 0;
      if (!__atomic_compare_exchange_n (&folders[i].taken, &expected, 1, 0, __ATOMIC_ACQUIRE,
                                        __ATOMIC_RELAXED))
        continue;
      folders[i].next = 0;
      memcpy (folders[i].name, name, strlen (name) + 1);
      return (DIR *) &folders[i];
    }
  errno = EMFILE;
  return NULL;
}

static struct dirent *next_entry (struct folder *folder)
{
  size_t size = strlen (folder->name);
  while (folder->next < file_count)
    {
      const struct file *file = &files[folder->next++];
      if (!file->name || strncmp (file->name, folder->name, size) || file->name[size] != '/')
        continue;
      const char *base = file->name + size + 1;
      size_t base_size = 0;
      while (base[base_size] && base[base_size] != '/')
        base_size++;
      if (base[base_size])
        continue; /* it lies in a folder below this one */
      folder->entry.d_ino = (ino_t) file->number;
      folder->entry.d_off = folder->next;
      folder->entry.d_reclen = sizeof folder->entry;
      folder->entry.d_type = DT_REG;
      memcpy (folder->entry.d_name, base, base_size + 1);
      return &folder->entry;
    }
  return NULL;
}

ANSWERS struct dirent *readdir (DIR *dir)
{
  ready ();
  struct folder *folder = ours (dir);
  return folder ? next_entry (folder) : next.readdir (dir);
}

_Static_assert (sizeof (struct dirent) == sizeof (struct dirent64), "one layout for both names");

ANSWERS struct dirent64 *readdir64 (DIR *dir)
{
  ready ();
  struct folder *folder = ours (dir);
  return folder ? (struct dirent64 *) next_entry (folder) : next.readdir64 (dir);
}

ANSWERS void rewinddir (DIR *dir)
{
  ready ();
  struct folder *folder = ours (dir);
  if (folder)
    folder->next = 0;
  else
    next.rewinddir (dir);
}

ANSWERS int closedir (DIR *dir)
{
  ready ();
  struct folder *folder = ours (dir);
  if (!folder)
    return next.closedir (dir);
  if (!__atomic_exchange_n (&folder->taken, 0, __ATOMIC_RELEASE))
    return fail (EBADF);
  return 0;
}

ANSWERS int dirfd (DIR *dir)
{
  ready ();
  return ours (dir) ? fail (ENOTSUP) : next.dirfd (dir);
}

/* --- Facts about a file ----------------------------------------------------- */

_Static_assert (sizeof (struct stat) == sizeof (struct stat64), "one layout for both names");

/* A folder of the table is no file of the kernel, so its facts are written here. */
static int describe_folder (struct stat *facts)
{
  static const struct stat folder = {
    .st_mode = S_IFDIR | S_IRUSR | S_IXUSR | S_IRGRP | S_IXGRP | S_IROTH | S_IXOTH,
    .st_nlink = 2,
    .st_ino = 1,
    .st_blksize = 4096,
  };
  memcpy (facts, &folder, sizeof folder);
  return 0;
}

/* lstat answers as stat: the program sees a file, and never the link to it. */
#define FACTS(CALL, STRUCT, FOLLOWS)                                                               \
  ANSWERS int CALL (const char *path, struct STRUCT *facts)                                        \
  {                                                                                                \
    char name[NAME_SIZE_MAX];                                                                      \
    struct place place = look_up (path, name);                                                     \
    switch (place.kind)                                                                            \
      {                                                                                            \
      case OUTSIDE:                                                                                \
        break;                                                                                     \
      case MISSING:                                                                                \
        return fail (place.error);                                                                 \
      case FILE_OF_TABLE:                                                                          \
        return next.FOLLOWS (place.file->link, facts);                                             \
      case FOLDER_OF_TABLE:                                                                        \
        return describe_folder ((struct stat *) facts);                                            \
      }                                                                                            \
    return next.CALL (path, facts);                                                                \
  }

FACTS (stat, stat, stat)
FACTS (stat64, stat64, stat64)
FACTS (lstat, stat, stat)
FACTS (lstat64, stat64, stat64)

static int access_folder (int mode)
{
  if (mode & ~(R_OK | W_OK | X_OK))
    return fail (EINVAL);
  return mode & W_OK ? fail (EACCES) : 0;
}

ANSWERS int access (const char *path, int mode)
{
  char name[NAME_SIZE_MAX];
  struct place place = look_up (path, name);
  switch (place.kind)
    {
    case OUTSIDE:
      break;
    case MISSING:
      return fail (place.error);
    case FILE_OF_TABLE:
      return next.access (place.file->link, mode);
    case FOLDER_OF_TABLE:
      return access_folder (mode);
    }
  return next.access (path, mode);
}

ANSWERS int faccessat (int folder, const char *path, int mode, int flags)
{
  char name[NAME_SIZE_MAX];
  struct place place = look_up (path, name);
  switch (place.kind)
    {
    case OUTSIDE:
      break;
    case MISSING:
      return fail (place.error);
    case FILE_OF_TABLE:
      return next.faccessat (folder, place.file->link, mode, flags & ~AT_SYMLINK_NOFOLLOW);
    case FOLDER_OF_TABLE:
      return access_folder (mode);
    }
  return next.faccessat (folder, path, mode, flags);
}

/* --- Opening ---------------------------------------------------------------- */

/* Answers what follows prefix in text, or NULL when text starts otherwise. */
static const char *after (const char *text, const char *prefix)
{
  size_t size = strlen (prefix);
  return strncmp (text, prefix, size) ? NULL : text + size;
}

/* Answers what follows the number of this process, or NULL for another one. */
static const char *after_own_number (const char *text)
{
  long total = 0;
  const char *at = text;
  /* Seven digits hold the largest number that Linux gives a process. */
  while (*at >= '0' && *at <= '9' && at - text < 7)
    total = total * 10 + (*at++ - '0');
  if (at == text || *text == '0')
    return NULL;
  /* It is asked each time, because a child that did not execute has its own. */
  return total == next.getpid () ? at : NULL;
}

/*
 * A library that names the frames of a crash takes the path of a mapping from
 * /proc/<pid>/maps and opens it below /proc/<pid>/root. For a memory file that is
 * /proc/<pid>/root/memfd:<name> (deleted), which exists nowhere. This answers the
 * file of the table that path means, or NULL. A path without a match is the
 * kernel's to refuse.
 */
static const struct file *mapped_file (const char *path)
{
  const char *process = after (path, "/proc/");
  if (!process)
    return NULL;
  const char *rest = after (process, "self");
  if (!rest)
    rest = after_own_number (process);
  if (rest)
    rest = after (rest, "/root/memfd:");
  if (!rest)
    return NULL;
  for (int i = 0; i < file_count; i++)
    {
      if (!files[i].name)
        continue;
      const char *end = after (rest, files[i].name + ROOT_SIZE + 1);
      if (end && !strcmp (end, " (deleted)"))
        return &files[i];
    }
  return NULL;
}

static int takes_mode (int flags)
{
  return (flags & O_CREAT) || (flags & O_TMPFILE) == O_TMPFILE;
}

/*
 * What the open calls share. It answers the path to go on with, or NULL when
 * errno says why there is none. There is no number to give for a folder of the
 * table, so opening one is not supported, as dirfd says too.
 */
static const char *path_to_open (const char *path, int *flags)
{
  char name[NAME_SIZE_MAX];
  struct place place = look_up (path, name);
  if (place.kind == OUTSIDE)
    {
      place.file = mapped_file (path);
      if (place.file)
        place.kind = FILE_OF_TABLE;
    }
  switch (place.kind)
    {
    case OUTSIDE:
      break;
    case MISSING:
      errno = place.error;
      return NULL;
    case FILE_OF_TABLE:
      /* The program names a file, and the link to it is ours to follow. */
      *flags &= ~O_NOFOLLOW;
      return place.file->link;
    case FOLDER_OF_TABLE:
      errno = ENOTSUP;
      return NULL;
    }
  return path;
}

#define OPEN(CALL)                                                                                 \
  ANSWERS int CALL (const char *path, int flags, ...)                                              \
  {                                                                                                \
    mode_t mode = 0;                                                                               \
    if (takes_mode (flags))                                                                        \
      {                                                                                            \
        va_list more;                                                                              \
        va_start (more, flags);                                                                    \
        mode = va_arg (more, mode_t);                                                              \
        va_end (more);                                                                             \
      }                                                                                            \
    if (!path)                                                                                     \
      return next.CALL (path, flags, mode);                                                        \
    path = path_to_open (path, &flags);                                                            \
    return path ? next.CALL (path, flags, mode) : -1;                                              \
  }

OPEN (open)
OPEN (open64)

#define OPENAT(CALL)                                                                               \
  ANSWERS int CALL (int folder, const char *path, int flags, ...)                                  \
  {                                                                                                \
    mode_t mode = 0;                                                                               \
    if (takes_mode (flags))                                                                        \
      {                                                                                            \
        va_list more;                                                                              \
        va_start (more, flags);                                                                    \
        mode = va_arg (more, mode_t);                                                              \
        va_end (more);                                                                             \
      }                                                                                            \
    if (!path)                                                                                     \
      return next.CALL (folder, path, flags, mode);                                                \
    path = path_to_open (path, &flags);                                                            \
    return path ? next.CALL (folder, path, flags, mode) : -1;                                      \
  }

OPENAT (openat)
OPENAT (openat64)

#define FOPEN(CALL)                                                                                \
  ANSWERS FILE *CALL (const char *path, const char *mode)                                          \
  {                                                                                                \
    int flags = 0;                                                                                 \
    if (!path)                                                                                     \
      return next.CALL (path, mode);                                                               \
    path = path_to_open (path, &flags);                                                            \
    return path ? next.CALL (path, mode) : NULL;                                                   \
  }

FOPEN (fopen)
FOPEN (fopen64)

/* --- Links ------------------------------------------------------------------- */

/* Answers a link that is ours, for path that is not OUTSIDE. */
static ssize_t read_own_link (const char *path, struct place place, char *to, size_t size)
{
  if (place.kind == MISSING)
    return fail (place.error);
  /* Of the names this library answers, only the program's own link is a link. */
  if (strcmp (path, OWN_LINK) || size == 0)
    return fail (EINVAL);
  size_t whole = strlen (own->name);
  if (size > whole)
    size = whole;
  memcpy (to, own->name, size);
  return (ssize_t) size;
}

ANSWERS ssize_t readlink (const char *path, char *to, size_t size)
{
  char name[NAME_SIZE_MAX];
  struct place place = look_up (path, name);
  if (place.kind == OUTSIDE)
    return next.readlink (path, to, size);
  return read_own_link (path, place, to, size);
}

ANSWERS ssize_t readlinkat (int folder, const char *path, char *to, size_t size)
{
  char name[NAME_SIZE_MAX];
  struct place place = look_up (path, name);
  if (place.kind == OUTSIDE)
    return next.readlinkat (folder, path, to, size);
  return read_own_link (path, place, to, size);
}

static char *resolve (struct place place, const char *name, char *to)
{
  if (place.kind == MISSING)
    {
      errno = place.error;
      return NULL;
    }
  size_t size = strlen (name) + 1;
  if (!to)
    to = next.malloc (size);
  if (to)
    memcpy (to, name, size);
  return to;
}

ANSWERS char *realpath (const char *path, char *to)
{
  char name[NAME_SIZE_MAX];
  struct place place = look_up (path, name);
  if (place.kind == OUTSIDE)
    return next.realpath (path, to);
  return resolve (place, name, to);
}

extern char *__realpath_chk (const char *, char *, size_t);

ANSWERS char *__realpath_chk (const char *path, char *to, size_t to_size)
{
  char name[NAME_SIZE_MAX];
  struct place place = look_up (path, name);
  /* The C library ends a program whose buffer is too small, and says so. */
  if (place.kind == OUTSIDE || to_size < PATH_MAX)
    return next.realpath_chk (path, to, to_size);
  return resolve (place, name, to);
}

/* --- Loading ------------------------------------------------------------------ */

/* The message of the last failed dlopen of this thread, for dlerror. It lies in
   the memory that each thread gets at its start, so nothing is allocated. */
static __thread char message[MESSAGE_SIZE];

/* No file has this name, so a message of the loader about it is ours. */
#define KEPT "/proc/self/fd/kept"

/*
 * Copies a message of the loader to message. The loader knows a file of the table
 * by its link, which tells a reader nothing, so each link becomes the name.
 */
static void keep_message (const char *text)
{
  static const char link[] = "/proc/self/fd/";
  size_t size = 0;
  while (*text && size < MESSAGE_SIZE - 1)
    {
      const char *digits = after (text, link), *end = digits;
      int number = 0;
      while (end && *end >= '0' && *end <= '9' && number < TABLE_FD)
        number = number * 10 + (*end++ - '0');
      const struct file *file = end > digits ? file_numbered (number) : NULL;
      if (!file || !file->name)
        {
          message[size++] = *text++;
          continue;
        }
      for (const char *name = file->name; *name && size < MESSAGE_SIZE - 1;)
        message[size++] = *name++;
      text = end;
    }
  message[size] = 0;
}

ANSWERS char *dlerror (void)
{
  ready ();
  const char *text = next.dlerror ();
  if (!text)
    return NULL;
  if (strncmp (text, KEPT, sizeof KEPT - 1))
    keep_message (text);
  return message;
}

/*
 * Opens a file of the table after the libraries it needs. The loader then finds
 * each of them, because it compares a needed name with the DT_SONAME of all that
 * is loaded before it searches a folder.
 *
 * The libraries are opened as the loader would have opened them for this file:
 *
 * - with its choice of RTLD_LAZY or RTLD_NOW, and of RTLD_DEEPBIND;
 * - without RTLD_GLOBAL. When the file itself asks for that, the loader gives it
 *   to the libraries of the file too;
 * - for as long as the file needs them. Each is closed again at the end, and from
 *   then on the file alone holds it.
 *
 * Nothing is remembered between two calls. The loader counts who holds a library
 * and runs its constructor once, whatever thread comes first, so two threads and
 * a file that is opened twice need nothing here.
 *
 * One difference stays. A library is bound before the file that needs it is
 * there, so it cannot use a symbol that only this file has. That is an error of
 * dlopen under RTLD_NOW, and never another symbol.
 */
static void *open_with_needs (const struct file *file, int flags)
{
  void *held[NEEDS_MAX], *opened = NULL;
  int count = 0;
  int library_flags = flags & (RTLD_LAZY | RTLD_NOW | RTLD_DEEPBIND);
  while (count < file->needs_count)
    {
      const struct file *library = file_numbered (needs[file->needs_first + count]);
      held[count] = next.dlopen (library->link, library_flags);
      if (!held[count])
        break;
      count++;
    }
  if (count == file->needs_count)
    opened = next.dlopen (file->link, flags);
  if (!opened)
    {
      const char *text = next.dlerror ();
      keep_message (text ? text : "the loader gave no reason");
    }
  while (count > 0)
    next.dlclose (held[--count]);
  /* Closing took the message of the loader away. This failure puts one in its
     place, so that dlerror answers as the C library does: once, and not after
     another call of this thread that went well. */
  if (!opened)
    next.dlopen (KEPT, RTLD_LAZY);
  return opened;
}

/*
 * The loader reads the address its caller returns to, and searches for a name
 * without a slash in the folders of that caller. The call below is therefore a
 * jump, so the loader sees the program's address and not one of this library. A
 * file with needs is opened by its link, which has a slash, so the loader does not
 * ask who called.
 *
 * A name that is missing goes on as it is, because only the loader can write the
 * message that dlerror answers. RTLD_NOLOAD asks whether a file is loaded, and
 * loads nothing. Flags that say neither RTLD_LAZY nor RTLD_NOW are the loader's
 * to refuse.
 */
ANSWERS void *dlopen (const char *path, int flags)
{
  char name[NAME_SIZE_MAX];
  struct place place = look_up (path, name);
  const char *found = place.kind == FILE_OF_TABLE ? place.file->link : path;
  int loads = (flags & (RTLD_LAZY | RTLD_NOW)) && !(flags & RTLD_NOLOAD);
  if (place.kind == FILE_OF_TABLE && place.file->needs_count > 0 && loads)
    return open_with_needs (place.file, flags);
  __attribute__ ((musttail)) return next.dlopen (found, flags);
}

/*
 * The loader knows a file of the table by its link, and nobody can tell which
 * file /proc/self/fd/31 was once the process is gone. The name comes from the
 * table, which is never written again, so it lives as long as the process.
 */
ANSWERS int dladdr (const void *address, Dl_info *info)
{
  ready ();
  int found = next.dladdr (address, info);
  if (!found || !info->dli_fname)
    return found;
  for (int i = 0; i < file_count; i++)
    if (files[i].name && !strcmp (files[i].link, info->dli_fname))
      {
        info->dli_fname = files[i].name;
        break;
      }
  return found;
}
