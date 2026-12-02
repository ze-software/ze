// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// The interface of a host file system mounted in the guest (vm.mount(),
// createKernel({ mounts })): what a file system implements (Fs, FsFile)
// and the shapes it takes and returns. MemoryFs (memfs.ts) and nodeFs()
// (node/nodefs.ts) implement it; the server that answers the guest with it
// is 9p.ts.

                                               

/** @internal Linux (asm-generic) errno values by name, for FsError and Node's error codes. */
export const ERRNO                                   = {
	EPERM: 1, ENOENT: 2, EINTR: 4, EIO: 5, ENXIO: 6, E2BIG: 7, ENOEXEC: 8, EBADF: 9, EAGAIN: 11,
	EWOULDBLOCK: 11, ENOMEM: 12, EACCES: 13, EFAULT: 14, EBUSY: 16, EEXIST: 17, EXDEV: 18, ENODEV: 19,
	ENOTDIR: 20, EISDIR: 21, EINVAL: 22, ENFILE: 23, EMFILE: 24, ENOTTY: 25, ETXTBSY: 26, EFBIG: 27,
	ENOSPC: 28, ESPIPE: 29, EROFS: 30, EMLINK: 31, EPIPE: 32, ERANGE: 34, EDEADLK: 35, ENAMETOOLONG: 36,
	ENOLCK: 37, ENOSYS: 38, ENOTEMPTY: 39, ELOOP: 40, ENODATA: 61, EPROTO: 71, EOVERFLOW: 75, EILSEQ: 84,
	EOPNOTSUPP: 95, ENOTSUP: 95, ECONNABORTED: 103, ECONNRESET: 104, ENOTCONN: 107, ETIMEDOUT: 110,
	ESTALE: 116, EDQUOT: 122, ECANCELED: 125,
};

/** Throw one from a handler to answer the guest with that errno: `code` is its name ("ENOENT"). */
export class FsError extends Error {
	         code        ;
	         errno        ;
	constructor(code        , message         ) {
		super(message === undefined || message === code ? code : `${code}: ${message}`);
		this.name = "FsError";
		this.code = code;
		this.errno = ERRNO[code] ?? ERRNO.EIO ;
	}
}

                                                    

                         
	                 
	                                                                             
	              
	              
	                                            
	             
	             
	               
	                 
	                 
	                 
	                                                                          
	                      
	                                                                                    
	                      
	   
	                                                                    
	                                                                    
	                                                                   
	                          
	   
	                 
 

/**
 * The uid and gid the guest sees for a file whose backend reports none
 * (nodeFs; MemoryFs's files until chowned): 1000, the distro images'
 * user, so that the guest's default user may write where the permission
 * bits let the owner. Root may anyway; the base shell shows the number.
 */
export const FS_DEFAULT_OWNER = 1000;

                             
	             
	                 
	                                                                                              
	                      
	                      
 

                            
	              
	             
	             
	              
	                 
	                 
 

                           
	                                 
	               
	                
	               
	                      
	                
	               
	               
	                                  
	                 
 

/** How the guest opens a file. */
                              
	              
	               
	                                    
	                  
	                
 

/**
 * An open file (Fs.open/create), used for the guest's reads, writes,
 * getattr, truncation and fsync until it closes it. It must keep working
 * after the path is renamed or removed. Without `write` the file cannot be
 * opened for writing (EACCES).
 */
                         
	                                                               
	                                 
	                                                               
	                                 
	                                              
	                             
	                             
 

/**
 * A file system by path: every path absolute and normalised ("/" the
 * root, no "." or ".." parts, names never contain "/"). getattr, readdir
 * and open are required. A missing change method answers EROFS (symlink
 * EOPNOTSUPP, link EPERM). Handlers may be async
 * and throw an FsError, or any Error with an errno `code` as Node's fs
 * errors have, to answer with that errno; anything else is EIO and logged.
 */
                     
	                                            
	                                                  
	                           
	                                                             
	                                                                                                    
	                                                          
	                                                       
	                                                           
	                                              
	                                                          
	                                                        
	                                                                                                
	                                                      
	   
	                                                                                                  
	                                                                                                          
	   
	                                                        
	                                                                        
	                                                            
	                                  
	                                                                                            
	                             
 
