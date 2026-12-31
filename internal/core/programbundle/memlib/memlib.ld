/*
 * Leaves out the section that names the compiler and the linker. A zig that a
 * package manager built names itself there, and its output would differ from that
 * of the official archive in this one text. zig cc has no option for it.
 */
SECTIONS { /DISCARD/ : { *(.comment) } } INSERT AFTER .bss;
