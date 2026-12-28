// Neck, shoulder, hip and ankle origins match the shared rig. Only numeric
// parameters and local paint values enter the drawing commands.
export type Stroke = {d:string; fill:string; width:number; stroke:string};
const ink="#201324";
function draw(d:string,fill="none",width=4,stroke=ink):Stroke {
  return {d,fill,width,stroke};
}
function oval(x:number,y:number,w:number,h:number,fill:string,width=0){
  return draw(`M${x-w} ${y}a${w} ${h} 0 1 0 ${2*w} 0a${w} ${h} 0 1 0 ${-2*w} 0`,fill,width);
}

export function figure(seed:number,role:number,colors:string[],accent:string) {
  function pick(count:number) {
    seed=(Math.imul(seed,1664525)+1013904223)>>>0;
    return Math.floor(seed/4294967296*count);
  }
  const [shirt,shadow,pants,shoe]=colors;
  const skin=["#ffd2ab","#ffc79f","#ffcea5","#edaa80"][pick(4)];
  const hair=["#c93244","#d83c44","#bf3043","#e04c45"][pick(4)];
  const dark="#8a2338", light="#ff8069";
  const w=39+pick(7),h=81+pick(9),chin=8+pick(9);
  const tie=-54-pick(18), length=47+pick(34), sweep=25+pick(18);
  const back:Stroke[]=[];
  const style=pick(4);
  if(style===0) {
    // Cascading braid with tapering overlapping locks.
    for(let i=5;i>=0;i--){
      const x=-w-9-i*4+Math.sin(i*2)*4;
      back.push(oval(x,tie+i*length/5,14-i,15-i,hair,3));
      back.push(oval(x-3,tie+i*length/5-5,5,3,light));
    }
  } else if(style===1) {
    const radius=18+pick(10);
    for(const x of [-w+4,w-9]){
      back.push(oval(x,tie,radius,radius-1,hair,4),oval(x-4,tie-9,radius*.5,4,light));
    }
  } else {
    back.push(draw(`M-28 ${tie+7}C-43 ${tie-37} ${-w-sweep} ${tie-20} ${-w-sweep} ${tie+10}Q${-w-sweep} ${tie+length-18} ${-w-sweep-20} ${tie+length-25}Q${-w-sweep-13} ${tie+length} ${-w-sweep+4} ${tie+length-9}l-9 13Q-40 ${tie+length+5} -44 ${tie+26}Q-44 ${tie+10} -28 ${tie+7}Z`,hair),
      draw(`M${-w-sweep-8} ${tie+length-4}q24 -9 29 -41q4 35 -29 41`,dark,0),
      draw(`M${-w-sweep+6} ${tie+3}q5 -17 22 -13`,"none",5,light),
      oval(-w,tie+6,7,13,accent,3));
  }
  if(style!==1) back.push(oval(-w+4,tie+4,11,9,accent,3));
  const face=[
    draw(`M-19 -3Q${-w-9} -9 ${-w-5} -43C${-w-4} ${-h-13} ${w+5} ${-h-16} ${w+3} -47L${w-3} -20Z`,hair),
    draw(`M-27 -44Q-20 ${-h+6} ${w-8} -62Q${w+1} -49 ${w} -30Q${w+6} 0 ${chin} 1Q-12 0 -23 -16Q-41 -17 -37 -30Q-34 -38 -26 -30Z`,skin),
    draw("M-31 -28q5 -2 6 6","none",3,"#bd7155"),
    oval(-7,-17,7,3,"#f59078"),oval(w-4,-19,4,2,"#f59078")
  ];
  const fringe=pick(14);
  const top=[
    draw(`M${-w} -37Q${-w} ${-h} 5 ${-h}Q${w} ${-h} ${w+4} -47Q${w-7} -48 ${w-13} -63Q${w-17} -52 ${fringe-1} -48l6 -11Q-8 -42 -18 -42L-21 -23L-28 -35Z`,hair,3),
    draw(`M${-w+9} -55Q-22 ${-h+7} 5 ${-h+8}Q-16 ${-h+14} ${-w+9} -55`,light,0),
    draw("M-27 -44l11 -7","none",4,accent)
  ];
  if(role===5) {
    const brim=46+pick(7);
    top.push(draw(`M-45 -62Q-45 ${-h-12} -3 ${-h-12}Q41 ${-h-12} 43 -68L${brim} -68Q${brim+7} -63 ${brim} -59Q-4 -61 -46 -51Z`,"#ffc54d"),
      draw(`M-8 ${-h-11}Q8 ${-h-9} 7 -70M-41 -61Q0 -72 43 -68`,"none",3,"#a65b2b"),
      draw(`M-33 -73q4 -10 15 -13`,"none",5,"#fff2a1"));
  }
  const eyes:Stroke[]=[],joy:Stroke[]=[];
  const eyeHeight=7+pick(4),spacing=24+pick(6);
  for(const x of [1,spacing]){
    eyes.push(oval(x,-31,5.3,eyeHeight,ink),oval(x+1,-35,2.1,2.4,"white"));
    joy.push(draw(`M${x-6} -29q6 -10 12 0`,"none",4));
    face.push(draw(`M${x-6} -43q6 ${-2-pick(5)} 11 -1`,"none",3));
  }
  const smile=5+pick(6);
  const mouth=draw(`M7 -14q9 ${smile} 18 -2`,"none",3);
  const cheering=draw("M4 -16Q15 -11 27 -18Q18 3 4 -16Z","#ec6373",3);
  const shoulder=30+pick(4),hem=29+pick(7),drop=role===4 ? 12 : pick(6);
  const torso=[
    draw(`M-12 -53Q${-shoulder} -51 ${-shoulder} -32L${-hem} ${drop}Q0 ${drop+7} ${hem} ${drop}L${shoulder} -34Q29 -53 13 -53Z`,shirt),
    draw(`M-25 -37L-14 -7L${hem-3} -4Q-4 3 ${-hem+3} -2Z`,shadow,0)
  ];
  if(role===5){
    torso.push(draw(`M-24 -46l7 -2 6 20h25l5 -20 8 3 -5 22 8 24h-60l11 -24Z`,pants,3),
      oval(-13,-25,3,3,accent),oval(16,-25,3,3,accent));
  } else if(role===4){
    torso.push(draw(`M-24 -43L-35 ${drop+7}L-7 ${drop+3}L2 -12L13 ${drop+3}L36 ${drop+6}L27 -43L4 -17Z`,shadow,3),
      draw("M-28 -10l12 -4M16 -14l11 4","none",3,accent));
  } else if(role===1){
    torso.push(draw("M-26 -45Q-48 -47 -34 -57Q-18 -66 8 -48L20 -40Q-11 -24 -26 -45Z",shadow),
      draw("M-15 -39L-12 -20M19 -39L18 -20","none",3,"#fff4df"),
      draw("M-23 -7L-15 -16H17L24 -7Q0 3 -23 -7Z",shadow,2));
  } else if(role===3){
    torso.push(draw(`M-20 -47L0 -14L19 -47L26 -38L16 -29L21 -25L3 -8V${drop}H-2V-8L-23 -26L-16 -32Z`,shadow,3));
  } else {
    torso.push(draw(`M2 -37V${drop}M-24 -11l7 -7M27 -11l-6 -7`,"none",3));
  }
  const neck=draw(`M-10 -13L-11 5Q2 ${12+pick(4)} 11 4V-12Z`,skin,3);
  const sleeve=11+pick(31)/10, cuff=8+pick(25)/10, fist=9+pick(24)/10;
  const upper=[draw(`M${-sleeve} 3Q${-sleeve} -13 0 -13Q${sleeve} -13 ${sleeve} 3L11 29Q0 37 -11 29Z`,shirt),
    draw(`M${-sleeve+4} 3L-7 23`,"none",4,shadow)];
  const lower=[draw(`M-11 1Q0 -13 11 1L${cuff} 24H${-cuff}Z`,role===5?skin:shirt),
    draw(`M${-cuff-1} 18h${2*cuff+2}v7H${-cuff-1}Z`,accent,3)];
  const hand=[draw(`M-8 25Q-15 33 -6 38Q${fist} 45 ${fist} 31Q10 22 5 25Q-2 20 -8 25Z`,skin),
    draw("M-5 28q4 -2 6 2","none",2,"#bd7155")];
  const thigh=12+pick(25)/10,shin=10+pick(25)/10,toe=23+pick(65)/10,boot=role===5?12:5+pick(4);
  const hips=draw(`M-28 -8H28L29 10Q0 ${15+pick(5)} -29 10Z`,pants);
  const upperLeg=draw(`M${-thigh} -3H${thigh}L12 27Q0 39 -12 27Z`,pants);
  const lowerLeg=[draw(`M-12 0Q0 -13 12 0L${shin} 24H${-shin}Z`,pants),draw("M-7 2L-6 15","none",4,shadow)];
  const foot=[draw(`M-13 ${-boot}H12L14 2Q${toe} 2 ${toe} 13V18H-15Z`,shoe),
    draw(`M-13 12H${toe-1}M4 0H13M6 5H16`,"none",3,shadow)];
  return {back,face,top,eyes,joy,mouth,cheering,torso,neck,upper,lower,hand,hips,upperLeg,lowerLeg,foot};
}
