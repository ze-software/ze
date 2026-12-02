// SPDX-License-Identifier: MIT
// Copyright (C) 2026 Pooya Parsa <pooya@pi0.io>
// Guest VA-API (va/PROTOCOL.md): what the codec adapters (va-vp9.ts,
// va-h264.ts, va-av1.ts) share with the session in va.ts: a VA picture as
// the driver sends it, the chunks an adapter makes of it, the adapter
// interface, and the bit writer and reader the headers are made with.

/** VA buffer types (va.h VABufferType) the decoders use. */
export const VA_BUF = { picture: 0, iqMatrix: 1, bitPlane: 2, sliceParameter: 4, sliceData: 5, huffmanTable: 12, probability: 13 }         ;

/** One VA buffer of a picture, as vaCreateBuffer had it: `num` elements of `size` bytes. */
                           
	             
	             
	            
	                 
 

/** A VA picture: everything vaRenderPicture got between vaBeginPicture and vaEndPicture. */
                            
	                                                                                
	            
	                
	                                                  
	                
	              
	               
	                                                     
	                 
	                                                                                                                                          
	               
 

/**
 * The slice data of a picture: each slice data buffer cut into the ranges
 * the slice parameter buffer before it gives (VASliceParameterBufferBase at
 * the start of each element, `size` bytes apart), or whole where none came
 * before it. Throws for a range outside its buffer, or ranges of more bytes
 * than it has (they would overlap).
 */
export function sliceRanges(p           )               {
	const out               = [];
	let params                  = null;
	for (const b of p.bufs) {
		if (b.type === VA_BUF.sliceParameter) {
			if (b.size < 12) throw new Error(`slice parameters of ${b.size} bytes (VASliceParameterBufferBase is 12)`);
			params = b;
		} else if (b.type === VA_BUF.sliceData) {
			if (!params) {
				out.push(b.data);
				continue;
			}
			const dv = new DataView(params.data.buffer, params.data.byteOffset, params.data.byteLength);
			let total = 0;
			for (let i = 0; i < params.num; i++) {
				const size = dv.getUint32(i * params.size, true), off = dv.getUint32(i * params.size + 4, true);
				if (off + size > b.data.length) throw new Error(`slice ${i}: bytes ${off} to ${off + size} of a slice data buffer of ${b.data.length}`);
				// slices do not overlap: more bytes than the buffer has would copy it many times over
				if ((total += size) > b.data.length) throw new Error(`slices of more bytes than their slice data buffer's ${b.data.length}`);
				out.push(b.data.subarray(off, off + size));
			}
			params = null;
		}
	}
	return out;
}

export function concat(parts              )             {
	if (parts.length === 1) return parts[0] ;
	let n = 0;
	for (const p of parts) n += p.length;
	const out = new Uint8Array(n);
	n = 0;
	for (const p of parts) out.set(p, n), (n += p.length);
	return out;
}

// ---- adapters ----

/** VideoDecoder.configure()'s codec string and description (the session adds the rest). */
                              
	              
	                         
 

/** One EncodedVideoChunk of a picture. */
                             
	                 
	                                                                              
	             
	                                                                                   
	                
	                                                                                                                
	                      
	                                                                                                            
	                
	   
	                                                                        
	                                                                             
	                                                                         
	   
	                  
	                                                                                                                  
	                          
	   
	                                                                        
	                                                                      
	                                                                    
	                                                                  
	                                                        
	   
	               
	   
	                                                                         
	                                                                        
	                                                                     
	                                                                       
	                                                                     
	   
	                                              
 

/** How a context's decoder is expected to give its outputs (vm.va.stats). */
                                                 

/**
 * One VA context's codec knowledge; the session does the rest (decoders,
 * timestamps, replay, flushes, picture ids, NV12). A new codec is a
 * CodecKind in va.ts's CODECS and an adapter.
 */
                               
	   
	                                                                        
	                                                       
	                                                                      
	                                                             
	   
	                             
	   
	                                                                    
	                                                                         
	                                                                        
	                                                                      
	                                       
	   
	                                    
	                                                                                                                                    
	                            
	                                                                                                                                
	               
	   
	                                                                    
	                                                                         
	                                                              
	   
	                  
	   
	                                                                       
	                                                                         
	                                            
	   
	                                    
	   
	                                                                         
	                                                                          
	                                                                         
	                                                                     
	                                                
	   
	                                                       
	   
	                                                                     
	                                                                    
	                                                                    
	   
	                                  
	   
	                                                                    
	                                                                        
	                                                                        
	                                                                     
	   
	                  
	                          
	                               
	                                                                                               
	                                                   
 

// ---- bits ----

/** Bits, most significant first: fixed-width fields, exp-Golomb codes (H.264, HEVC) and AV1's ns, su, le and leb128. */
export class BitWriter {
	#out           = [];
	#acc = 0;
	#n = 0;

	bit(b        )       {
		this.#acc = (this.#acc << 1) | (b & 1);
		if (++this.#n === 8) {
			this.#out.push(this.#acc);
			this.#acc = 0;
			this.#n = 0;
		}
	}

	/** v in `bits` bits (up to 32) */
	u(bits        , v        )       {
		if (!Number.isInteger(v) || v < 0 || v >= 2 ** bits) throw new RangeError(`u(${bits}) of ${v}`);
		for (let i = bits - 1; i >= 0; i--) this.bit(Math.floor(v / 2 ** i) & 1);
	}

	ue(v        )       {
		if (!Number.isInteger(v) || v < 0 || v > 0xfffffffe) throw new RangeError(`ue(v) of ${v}`);
		const x = v + 1, len = 31 - Math.clz32(x);
		this.u(len, 0);
		this.u(len + 1, x);
	}

	se(v        )       {
		this.ue(v > 0 ? 2 * v - 1 : -2 * v);
	}

	/** AV1 su(n): n bits, two's complement */
	su(n        , v        )       {
		if (!Number.isInteger(v) || v < -(2 ** (n - 1)) || v >= 2 ** (n - 1)) throw new RangeError(`su(${n}) of ${v}`);
		this.u(n, v < 0 ? v + 2 ** n : v);
	}

	/** AV1 ns(n): v in [0, n) */
	ns(n        , v        )       {
		if (!Number.isInteger(v) || v < 0 || v >= n) throw new RangeError(`ns(${n}) of ${v}`);
		const w = 32 - Math.clz32(n), m = 2 ** w - n;
		if (v < m) return this.u(w - 1, v);
		const t = v + m;
		this.u(w - 1, t >>> 1);
		this.bit(t & 1);
	}

	/** rbsp_trailing_bits (H.264, HEVC) and AV1's trailing_bits */
	trailing()       {
		this.bit(1);
		while (this.#n) this.bit(0);
	}

	/** zero bits up to a byte boundary (AV1's byte_alignment) */
	align()       {
		while (this.#n) this.bit(0);
	}

	/** whole bytes, at a byte boundary */
	bytes8(d            )       {
		if (this.#n) throw new Error("not byte aligned");
		for (const b of d) this.#out.push(b);
	}

	get bits()         {
		return this.#out.length * 8 + this.#n;
	}

	bytes()             {
		if (this.#n) throw new Error("RBSP not byte aligned");
		return Uint8Array.from(this.#out);
	}
}

/** Reads bits (for H.264 and HEVC: RBSP without emulation prevention bytes, which more() knows the end of). */
export class BitReader {
	#d            ;
	#pos = 0;
	#end        ;

	constructor(d            ) {
		this.#d = d;
		// the rbsp_stop_one_bit: the last 1 bit
		let e = d.length * 8;
		while (e > 0 && !((d[(e - 1) >> 3]  >> (7 - ((e - 1) & 7))) & 1)) e--;
		this.#end = e > 0 ? e - 1 : 0;
	}

	get pos()         {
		return this.#pos;
	}

	bit()         {
		if (this.#pos >= this.#d.length * 8) throw new Error(`cut short (${this.#d.length} bytes)`);
		const b = (this.#d[this.#pos >> 3]  >> (7 - (this.#pos & 7))) & 1;
		this.#pos++;
		return b;
	}

	u(n        )         {
		let v = 0;
		while (n--) v = v * 2 + this.bit();
		return v;
	}

	/** n bits passed over (throws, as reading them would, when fewer are left) */
	skip(n        )       {
		if (!(n >= 0) || this.#pos + n > this.#d.length * 8) throw new Error(`cut short (${this.#d.length} bytes)`);
		this.#pos += n;
	}

	ue()         {
		let z = 0;
		while (!this.bit()) if (++z > 31) throw new Error("an exp-Golomb code longer than 32 bits");
		return 2 ** z - 1 + this.u(z);
	}

	se()         {
		const k = this.ue();
		return k % 2 ? (k + 1) / 2 : -(k / 2);
	}

	/** AV1 su(n) */
	su(n        )         {
		const v = this.u(n);
		return v >= 2 ** (n - 1) ? v - 2 ** n : v;
	}

	/** AV1 ns(n) */
	ns(n        )         {
		const w = 32 - Math.clz32(n), m = 2 ** w - n, v = this.u(w - 1);
		return v < m ? v : (v << 1) - m + this.bit();
	}

	/** zero bits to a byte boundary */
	align()       {
		while (this.#pos & 7) this.bit();
	}

	/** more_rbsp_data(): bits left before the rbsp_stop_one_bit */
	more()          {
		return this.#pos < this.#end;
	}
}

/** AV1 leb128() of v (at most 8 bytes; for sizes below 2^32). */
export function leb128(v        )           {
	const out           = [];
	do {
		let b = v % 128;
		v = Math.floor(v / 128);
		if (v) b |= 0x80;
		out.push(b);
	} while (v);
	return out;
}
