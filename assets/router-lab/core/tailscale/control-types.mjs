// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// Wire types of the Tailscale control protocol (tailcfg in tailscale.com),
// as JSON: only the fields the control client reads or sends are typed, the
// rest pass through. Also the text forms of keys ("nodekey:<hex>", ...).

// ---- Keys ----

/** Prefixes of Tailscale's key text forms. */
                                                                                

/** Encodes a raw 32-byte key as "<prefix>:<hex>". */
export function keyToText(prefix           , raw            )         {
	if (raw.length !== 32) throw new Error(`key: ${prefix} key must be 32 bytes`);
	let s = prefix + ":";
	for (let i = 0; i < 32; i++) s += raw[i] .toString(16).padStart(2, "0");
	return s;
}

/** Decodes "<prefix>:<hex>" (prefix checked when given) into 32 raw bytes. */
export function keyFromText(text        , prefix            )             {
	const colon = text.indexOf(":");
	const got = colon < 0 ? "" : text.slice(0, colon);
	if (colon < 0 || (prefix && got !== prefix)) throw new Error(`key: expected ${prefix ?? "<prefix>"}:<hex>, got ${JSON.stringify(text.slice(0, 16))}`);
	const hex = text.slice(colon + 1);
	if (!/^[0-9a-fA-F]{64}$/.test(hex)) throw new Error(`key: bad hex in ${got} key`);
	const out = new Uint8Array(32);
	for (let i = 0; i < 32; i++) out[i] = parseInt(hex.slice(2 * i, 2 * i + 2), 16);
	return out;
}

/** The all-zero node key Go sends for an unset key.NodePublic. */
export const ZERO_NODE_KEY = "nodekey:" + "0".repeat(64);

// ---- tailcfg ----

/** tailcfg.NetInfo (what the client knows about its network). */
                          
	                                            
	                       
	                                                            
	                                     
	                                                                
	                            
	                             
	                           
	                                       
	                      
	                  
	                       
 

/** tailcfg.Hostinfo. */
                           
	                    
	                      
	                       
	            
	                   
	                  
	                
	             
	                     
	                       
	                       
	                  
	                                
	                           
	                                 
	                       
 

/** tailcfg.RegisterRequest. */
                                  
	                
	                
	                   
	               
	                            
	                                             
	                
	                                                                                 
	                  
	                   
	                    
	                   
	                 
 

/** tailcfg.User / Login, as the register response carries them. */
                           
	            
	                     
	                   
	                       
	                       
 

/** tailcfg.RegisterResponse. */
                                   
	                
	                 
	                         
	                            
	                                                                  
	                 
	               
	                       
 

/** tailcfg.MapRequest. */
                             
	                
	                                                                  
	                  
	                    
	                
	                 
	                 
	                   
	                          
	                       
	                         
	                     
	                         
	                 
	                   
	                    
	                      
 

/** tailcfg.DERPNode. */
                           
	             
	                 
	                 
	                  
	              
	              
	                  
	                   
	                  
	                           
	                    
	                    
	                       
 

/** tailcfg.DERPRegion. */
                             
	                 
	                   
	                   
	                  
	                   
	                
	                          
	                  
	                       
 

/** tailcfg.DERPMap. Regions is keyed by the region ID in decimal. */
                          
	                                                      
	                                    
	                             
	                       
 

/** tailcfg.Node, as normalised by the client (see TailNode). */
                           
	           
	                  
	                                         
	              
	              
	                
	            
	                                                                               
	                   
	                      
	                 
	                  
	                                           
	                     
	                             
	                         
	                     
	                                                 
	              
	                  
	                    
	                 
	             
	                
	                         
	                         
	                        
	                            
	                        
	                                          
	                              
	                      
	                              
	                  
	                          
	                   
	                       
 

/**
 * A node of the netmap (self or peer): tailcfg.Node with the legacy DERP
 * field folded into HomeDERP and AllowedIPs filled in from Addresses when
 * the server left it out.
 */
                                            
	                     
	                    
	                    
	                                           
	                 
 

/** tailcfg.PeerChange (MapResponse.PeersChangedPatch). */
                             
	               
	                    
	             
	                                          
	                     
	             
	                      
	                  
	                 
	                  
	                   
 

/** tailcfg.FilterRule. */
                             
	                 
	                   
	                                                                                          
	                   
	                     
	                       
 

/** dnstype.Resolver. */
                              
	              
	                               
	                          
	                       
 

/** tailcfg.DNSConfig. */
                            
	                          
	                                              
	                                  
	                   
	                  
	                       
	                       
	                                                                
	                       
 

/** tailcfg.UserProfile. */
                              
	           
	                   
	                     
	                       
	                       
 

/** tailcfg.PingRequest. */
                              
	            
	                     
	              
	               
	            
	                  
 

/** tailcfg.MapResponse. */
                              
	                          
	             
	                    
	                          
	                       
	                
	                  
	                   
	                          
	                        
	                                 
	                                         
	                                       
	                      
	                
	                                   
	                                                    
	                             
	                         
	                    
	                     
	                
	                       
 

/** GET /key response (tailcfg.OverTLSPublicKeyResponse). */
                             
	                         
	                                   
	                  
 
