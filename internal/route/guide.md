Reglas de tamaño y riesgo. Son dos ejes independientes.

Tamaño. El cambio es chico si se cumplen las tres:
- se entiende con 3 lecturas o unos 10k tokens;
- no toca ningún ítem de riesgo;
- se podría retomar sólo con el pedido y el git diff.
La cantidad de archivos no deciden: un cambio en muchos archivos puede ser chico y uno en un archivo puede ser grande.

Riesgo. Al terminar declarás "Risk: item N (motivo)" o "Risk: none". Ítems:
1) datos irreversibles;
2) seguridad;
3) contratos que otros usan: cambiar o sacar, no agregar; también tocar código compartido que usa otro comportamiento no pedido;
4) concurrencia;
5) entrega o entorno: instaladores, release, CI, deploy, dependencias;
6) ningún test atraparía una regresión.
"No sé" cuenta como riesgo sólo si una mirada acotada no alcanza para saberlo.
Un cambio puramente visual (CSS, layout, estilos) cae en el ítem 6 pero no escala: se declara con --visual y el usuario lo mira.
